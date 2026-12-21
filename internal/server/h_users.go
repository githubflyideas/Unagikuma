package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/store"
)

type userReq struct {
	Username string   `json:"username"`
	Password string   `json:"password"`
	Role     string   `json:"role"`
	Areas    []string `json:"areas"`
	// Groups of monitors the account sees (empty: all); nil leaves them
	// as they are.
	Groups *[]string `json:"groups"`
	// Person, when creating, is the person in the user list who gets this
	// login; without it a new person is listed for the login.
	Person int64 `json:"person"`
}

// cleanAreas keeps sections only for operators: other roles see or change
// everything they are allowed to.
func (q *userReq) cleanAreas() []string {
	if q.Role != store.RoleOperator {
		return nil
	}
	var out []string
	for _, a := range q.Areas {
		if a = strings.TrimSpace(a); a != "" && a != "*" {
			out = append(out, a)
		}
	}
	return out
}

// checkRestriction refuses a restriction that cannot be kept as asked. An
// empty list means "all", and "*" alone says so too; but a list with a
// blank entry, a line break, or "*" beside names would be cleaned down to
// something broader than the administrator meant (even to nothing, that is
// to no limit at all), so it is refused instead of guessed at.
func checkRestriction(field string, list []string, star bool) error {
	for _, a := range list {
		switch {
		case strings.TrimSpace(a) == "":
			return Errorf(http.StatusBadRequest, CodeInvalid, "%s has an empty entry: name the %s or leave the list empty for all", field, field)
		case strings.ContainsAny(a, "\r\n\x00"):
			return Errorf(http.StatusBadRequest, CodeInvalid, "%s: a name cannot contain a line break", field)
		case star && strings.TrimSpace(a) == "*" && len(list) > 1:
			return Errorf(http.StatusBadRequest, CodeInvalid, `%s: "*" (all) cannot be listed beside names`, field)
		}
	}
	return nil
}

// checkRestrictions validates what an account is limited to.
func (q *userReq) checkRestrictions() error {
	if q.Role == store.RoleOperator {
		if err := checkRestriction("areas", q.Areas, true); err != nil {
			return err
		}
	}
	if q.Groups != nil {
		return checkRestriction("groups", *q.Groups, false)
	}
	return nil
}

func validUsername(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func userError(err error) error {
	var lim *store.UserLimitError
	switch {
	case errors.As(err, &lim):
		return quotaError(err)
	case errors.Is(err, store.ErrUserExists):
		return Errorf(http.StatusConflict, CodeConflict, "%v", err)
	case errors.Is(err, store.ErrLastAdmin):
		return Errorf(http.StatusConflict, CodeConflict, "%v", err)
	case errors.Is(err, store.ErrNotFound):
		return notFound("user")
	}
	return Errorf(http.StatusBadRequest, CodeInvalid, "%v", err)
}

func (s *Server) usersList(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.app.Store().Users()
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": list}, nil
}

// roleGate: free accounts are administrators; the operator and viewer
// roles are registered-only.
func (s *Server) roleGate(role string) error {
	if role != "" && role != store.RoleAdmin && !s.app.License().State().Registered {
		return registrationError(s)
	}
	return nil
}

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request) (any, error) {
	var q userReq
	if err := decodeJSON(r, s.maxBody(), &q); err != nil {
		return nil, err
	}
	if err := s.roleGate(q.Role); err != nil {
		return nil, err
	}
	if q.Role == "" {
		q.Role = store.RoleAdmin
	}
	if err := q.checkRestrictions(); err != nil {
		return nil, err
	}
	if !validUsername(q.Username) {
		return nil, Errorf(http.StatusBadRequest, CodeInvalid, "invalid username")
	}
	if err := s.app.AllowAdd("users"); err != nil {
		return nil, quotaError(err)
	}
	if q.Person != 0 {
		if _, err := s.app.Store().UserID(q.Username); err == nil {
			return nil, userError(store.ErrUserExists)
		}
		if err := s.app.Store().SetPersonLogin(q.Person, q.Username); err != nil {
			return nil, notFound("person")
		}
	}
	id, err := s.app.Store().CreateUserRole(q.Username, q.Password, q.Role, q.cleanAreas())
	if err != nil {
		if q.Person != 0 {
			_ = s.app.Store().SetPersonLogin(q.Person, "")
		}
		return nil, userError(err)
	}
	groups := q.cleanGroups()
	if len(groups) > 0 {
		if err := s.app.Store().SetGroups(id, groups); err != nil {
			_ = s.app.Store().DeleteUser(id)
			return nil, err
		}
	}
	if _, err := s.app.Store().LinkUsers(); err == nil {
		s.app.DirectoryChanged()
	}
	s.log.Info("user created", "user", q.Username, "role", q.Role, "by", authOf(r).user)
	auditOf(r).note("role", q.Role).note("areas", q.cleanAreas()).note("groups", groups).target = q.Username
	return map[string]any{"id": id}, nil
}

func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, notFound("user")
	}
	var q userReq
	if err := decodeJSON(r, s.maxBody(), &q); err != nil {
		return nil, err
	}
	if err := q.checkRestrictions(); err != nil {
		return nil, err
	}
	if err := s.roleGate(q.Role); err != nil {
		return nil, err
	}
	st := s.app.Store()
	before, found := s.userByID(id)
	if !found {
		return nil, notFound("user")
	}
	a := auditOf(r)
	a.target = before.Username
	if q.Groups != nil {
		groups := q.cleanGroups()
		a.note("groups", map[string]any{"before": before.Groups, "after": groups})
		if err := st.SetGroups(id, groups); err != nil {
			return nil, userError(err)
		}
	}
	if q.Role != "" {
		a.note("before", map[string]any{"role": before.Role, "areas": before.Areas}).note("after", map[string]any{"role": q.Role, "areas": q.cleanAreas()})
		if err := st.SetRole(id, q.Role, q.cleanAreas()); err != nil {
			return nil, userError(err)
		}
		// API tokens are an administrator's: an account moved to another
		// role loses the ones it made.
		if before.Role == store.RoleAdmin && q.Role != store.RoleAdmin {
			n, err := st.DeleteUserTokens(id)
			if err != nil {
				return nil, err
			}
			a.note("tokens_revoked", n)
		}
	}
	if q.Password != "" {
		if err := st.SetPassword(id, q.Password); err != nil {
			return nil, userError(err)
		}
	}
	if q.Password != "" {
		a.note("password", "reset")
	}
	s.log.Info("user changed", "id", id, "role", q.Role, "password", q.Password != "", "by", authOf(r).user)
	return map[string]any{"ok": true}, nil
}

func (s *Server) userDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, notFound("user")
	}
	if id == authOf(r).userID {
		return nil, Errorf(http.StatusConflict, CodeConflict, "you cannot delete your own account")
	}
	before, _ := s.userByID(id)
	if err := s.app.Store().DeleteUser(id); err != nil {
		return nil, userError(err)
	}
	auditOf(r).note("role", before.Role).note("areas", before.Areas).target = before.Username
	// The person stays, without the login: their addresses and history
	// remain for notifications.
	if err := s.app.Store().UnlinkUser(before.Username); err == nil {
		s.app.DirectoryChanged()
	}
	return map[string]any{"ok": true}, nil
}

// cleanGroups are the request's groups, trimmed, without repeats.
func (q *userReq) cleanGroups() []string {
	if q.Groups == nil {
		return nil
	}
	return cleanList(*q.Groups)
}

// userByID finds an account for the audit log ("" when unknown).
func (s *Server) userByID(id int64) (store.User, bool) {
	list, _ := s.app.Store().Users()
	for _, u := range list {
		if u.ID == id {
			return u, true
		}
	}
	return store.User{Username: strconv.FormatInt(id, 10)}, false
}
