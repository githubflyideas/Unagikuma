package web

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/i18n"
)

// Every text key the console names outright, t('ui.x.y'), is in the
// English catalog. A key that is not is shown as itself, in every language
// ("ui.mon.delete (1)" on a button). Keys built from a prefix, t('status.' +
// s), end in a dot here and cannot be checked.
func TestConsoleTextKeysExist(t *testing.T) {
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	cat, _ := i18n.Catalog("en")
	var en map[string]string
	if err := json.Unmarshal(cat, &en); err != nil {
		t.Fatal(err)
	}
	has := func(k string) bool {
		if _, ok := en[k]; ok {
			return true
		}
		for e := range en { // a plural: key.one, key.other
			if strings.HasPrefix(e, k+".") {
				return true
			}
		}
		return false
	}
	use := regexp.MustCompile(`\b(?:t|tn)\(\s*['"]([A-Za-z0-9_.\-]+)['"]`)
	missing := map[string]string{}
	err = fs.WalkDir(ui, "js", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		b, err := fs.ReadFile(ui, path)
		if err != nil {
			return err
		}
		for _, m := range use.FindAllStringSubmatch(string(b), -1) {
			if k := m[1]; !strings.HasSuffix(k, ".") && !has(k) {
				missing[k] = path
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range missing {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Errorf("%s names the text %q, which no language has", missing[k], k)
	}
}
