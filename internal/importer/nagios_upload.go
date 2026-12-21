package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// NagiosUpload only reads bytes supplied by the client. Never resolve
// cfg_file, cfg_dir or resource_file against the server's filesystem.
func NagiosUpload(data []byte, contentType string, existing *config.Config, o Options) (*Result, error) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "multipart/") {
		return Nagios(data, existing, o)
	}
	typ, params, err := mime.ParseMediaType(contentType)
	if err != nil || typ != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("invalid Nagios multipart upload")
	}
	// HTTP already caps the entire request (including headers) at 32 MiB.
	reader := multipart.NewReader(bytes.NewReader(data), params["boundary"])
	in := &NagiosFiles{Name: "upload"}
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("incomplete Nagios upload")
		}
		name := path.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		if part.FormName() != "files" || name == "." || name == ".." || name == "/" || len(name) > 255 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, errors.New("expected named Nagios files in field files")
		}
		if len(in.Parts) >= maxNagiosFiles {
			return nil, fmt.Errorf("too many Nagios files (limit %d)", maxNagiosFiles)
		}
		b, err := io.ReadAll(part)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s", name)
		}
		in.Parts = append(in.Parts, NagiosPart{Path: name, Data: bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))})
	}
	if len(in.Parts) == 0 {
		return nil, errors.New("select at least one Nagios object file")
	}
	// The same file added twice (same name, same bytes) is one file.
	seenFiles := map[string]bool{}
	parts := in.Parts[:0]
	for _, part := range in.Parts {
		key := part.Path + "\x00" + string(part.Data)
		if seenFiles[key] {
			continue
		}
		seenFiles[key] = true
		parts = append(parts, part)
	}
	in.Parts = parts
	sort.SliceStable(in.Parts, func(i, j int) bool {
		a, b := in.Parts[i], in.Parts[j]
		if a.Path == b.Path {
			return bytes.Compare(a.Data, b.Data) < 0
		}
		return a.Path < b.Path
	})
	res, err := nagiosInput(in, existing, o, true)
	if err == nil && len(res.Records) == 0 {
		res.Blocked = true
	}
	return res, err
}

// Report ambiguous object identities before the converter indexes them.
// Different services may legitimately share a description on different hosts.
func checkUploadObjects(objs []*nagObj, locations map[*nagObj]string) ([]string, error) {
	keys := map[string]string{"host": "host_name", "command": "command_name", "hostgroup": "hostgroup_name", "contact": "contact_name", "contactgroup": "contactgroup_name", "timeperiod": "timeperiod_name", "servicegroup": "servicegroup_name"}
	seen := map[string]string{}
	templates := map[string]bool{}
	for _, obj := range objs {
		v := obj.vals
		register := func(kind, name string) error {
			if name == "" {
				return nil
			}
			key := kind + "\x00" + name
			if prev := seen[key]; prev != "" {
				return fmt.Errorf("duplicate %s %q in %s and %s", kind, name, prev, locations[obj])
			}
			seen[key] = locations[obj]
			return nil
		}
		if name := v["name"]; name != "" {
			templates[obj.typ+"\x00"+name] = true
			if err := register(obj.typ+" template", name); err != nil {
				return nil, err
			}
		}
		if v["register"] == "0" {
			continue
		}
		if obj.typ == "service" && v["service_description"] != "" && (v["host_name"] != "" || v["hostgroup_name"] != "") {
			target := fmt.Sprintf("service (hosts %q, groups %q)", v["host_name"], v["hostgroup_name"])
			if err := register(target, v["service_description"]); err != nil {
				return nil, err
			}
		}
		if k := keys[obj.typ]; k != "" {
			if err := register(obj.typ, v[k]); err != nil {
				return nil, err
			}
		}
	}
	var warnings []string
	for _, obj := range objs {
		for _, name := range splitList(obj.vals["use"]) {
			key := obj.typ + "\x00" + name
			if !templates[key] {
				warnings = append(warnings, fmt.Sprintf("%s: missing %s template %q; include its definition before importing", locations[obj], obj.typ, name))
				templates[key] = true
			}
		}
	}
	return warnings, nil
}
