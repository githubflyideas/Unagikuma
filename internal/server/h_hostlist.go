package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/hostlist"
)

// A list of hosts from another system becomes monitors in two steps: the
// preview reads and cleans the list (from text or from a link) and says what
// exists already; the import creates the checks an administrator chose. A
// list never carries anything but hosts, and nothing is created until the
// import.

const hostlistBody = 6 << 20

// errNothingToChange ends an edit that found every check already there.
var errNothingToChange = errors.New("nothing to change")

// kindSuffix is what follows a host's id in the name of a check it made.
var kindSuffix = regexp.MustCompile(`^(ping|snmp|(ssh|tcp|http|https)-[0-9]+)$`)

func (s *Server) hostlistPreview(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		URL  string        `json:"url"`
		Data *string       `json:"data"`
		Auth hostlist.Auth `json:"auth"`
	}
	if err := decodeJSON(r, hostlistBody, &req); err != nil {
		return nil, err
	}
	if (req.URL == "") == (req.Data == nil) {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "give either a link (url) or the list itself (data)")
	}
	a := auditOf(r)
	var data []byte
	source := "text"
	if req.Data != nil {
		if len(*req.Data) > hostlist.MaxBytes {
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "the list is larger than %d MB", hostlist.MaxBytes>>20)
		}
		data = []byte(*req.Data)
	} else {
		source = hostlist.Mask(req.URL)
		a.target = source
		b, err := hostlist.Fetch(r.Context(), req.URL, req.Auth)
		if err != nil {
			a.note("source", source).note("error", err.Error())
			return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
		}
		data = b
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	hosts, skipped, err := hostlist.Parse(data)
	if err != nil {
		a.note("source", source).note("sha256", digest).note("error", err.Error())
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
	}
	a.note("source", source).note("sha256", digest).note("hosts", len(hosts)).note("skipped", len(skipped))
	if skipped == nil {
		skipped = []hostlist.Skip{}
	}
	if hosts == nil {
		hosts = []hostlist.Host{}
	}
	ids := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		ids[h.ID] = true
	}
	existing := []string{}
	for _, m := range s.app.Config().Config.Monitors {
		for i, c := range m.Name {
			if c == '-' && ids[m.Name[:i]] && kindSuffix.MatchString(m.Name[i+1:]) {
				existing = append(existing, m.Name)
				break
			}
		}
	}
	return map[string]any{"hosts": hosts, "skipped": skipped, "existing": existing, "kinds": hostlist.Kinds, "classes": hostlist.Classes(), "sha256": digest, "source": source}, nil
}

type hostlistSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func (s *Server) hostlistImport(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		Items  []hostlist.Item `json:"items"`
		SHA256 string          `json:"sha256"`
	}
	if err := decodeJSON(r, hostlistBody, &req); err != nil {
		return nil, err
	}
	if len(req.Items) > hostlist.MaxHosts {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "more than %d hosts", hostlist.MaxHosts)
	}
	skipped := []hostlistSkip{}
	var todo []hostlist.Monitor
	for _, it := range req.Items {
		if len(it.Adds) > 12 {
			skipped = append(skipped, hostlistSkip{it.ID, "too many checks for one host"})
			continue
		}
		for _, add := range it.Adds {
			m, err := hostlist.Build(it, add)
			if err != nil {
				name := hostlist.Text(it.ID, 48)
				if n, _, nerr := hostlist.Name(it.ID, add); nerr == nil && hostlist.ValidID(it.ID) {
					name = n
				}
				skipped = append(skipped, hostlistSkip{name, err.Error()})
				continue
			}
			if add.Kind == "snmp" && (!config.ValidName(add.Secret) || !s.app.SecretStore().Has(add.Secret)) {
				skipped = append(skipped, hostlistSkip{m.Name, "the secret " + hostlist.Text(add.Secret, 40) + " does not exist: add it under Secrets first"})
				continue
			}
			todo = append(todo, m)
		}
	}
	added := []string{}
	if len(todo) > 0 {
		var made []string
		var left []hostlistSkip
		st, err := s.editConfig(r, "import of a host list", func(f *config.File) error {
			made, left = made[:0], left[:0]
			for _, m := range todo {
				if _, ok := f.Record(m.Name); ok {
					left = append(left, hostlistSkip{m.Name, "already exists"})
					continue
				}
				spec := config.RecordSpec{Name: m.Name, Type: m.Type, Target: m.Target}
				for _, o := range m.Opts {
					spec.Opts = append(spec.Opts, config.Opt{Key: o[0], Value: o[1]})
				}
				if err := f.UpsertRecord(spec); err != nil {
					left = append(left, hostlistSkip{m.Name, err.Error()})
					continue
				}
				made = append(made, m.Name)
			}
			if len(made) == 0 {
				return errNothingToChange
			}
			return nil
		})
		skipped = append(skipped, left...)
		switch {
		case errors.Is(err, errNothingToChange):
		case err != nil:
			return nil, s.configError(err)
		default:
			added = append(added, made...)
			out := s.saved(st)
			out["added"], out["skipped"] = added, skipped
			s.noteHostlistImport(r, added, len(skipped))
			return out, nil
		}
	}
	return map[string]any{"added": added, "skipped": skipped}, nil
}

func (s *Server) noteHostlistImport(r *http.Request, added []string, skipped int) {
	shown := added
	if len(shown) > 50 {
		shown = shown[:50]
	}
	a := auditOf(r).note("added", shown).note("count", len(added)).note("skipped", skipped)
	a.target = "hostlist"
}
