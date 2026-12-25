package i18n

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// mainlandTerms are words and character forms that read as mainland
// Chinese (or as a character-by-character conversion from Simplified)
// in Taiwan. Each has a Taiwan form, used by the zh-TW catalog instead.
var mainlandTerms = []string{
	"服務器", "網絡", "默認", "數據", "軟件", "用戶名", "登錄", "視頻", "鏈接",
	"菜單", "創建", "導入", "導出", "集群", "插件", "端口", "內置", "自定義",
	"保存", "隻讀", "爲", "裏", "啓",
}

func TestZhTWUsesTaiwanTerms(t *testing.T) {
	for k, v := range catalogs["zh-TW"] {
		for _, term := range mainlandTerms {
			if strings.Contains(v, term) {
				t.Errorf("zh-TW %s uses the mainland form %q: %q", k, term, v)
			}
		}
	}
}

var (
	codeOrOption = regexp.MustCompile("\\{\\{[^}]*\\}\\}|\\{[a-z0-9_]+\\}|`[^`]*`|https?://\\S+|\\S+=\\S*")
	englishWord  = regexp.MustCompile(`[A-Za-z']+`)
	stopWords    = map[string]bool{"the": true, "and": true, "of": true, "to": true, "is": true, "a": true, "in": true,
		"for": true, "with": true, "when": true, "that": true, "this": true, "not": true, "are": true, "be": true,
		"by": true, "or": true, "on": true, "as": true, "from": true, "it": true, "an": true, "at": true, "must": true}
)

// staleEnglishKnown lists texts still left in an older English wording,
// waiting for a translator. Remove a key once it is translated; never add one.
var staleEnglishKnown = map[string][]string{
	"ar": {"ui.opt.absent", "ui.opt.expect", "ui.opt.expect-num", "ui.opt.json-expect", "ui.opt.json-expect-num", "ui.opt.keyword"},
	"bn": {"ui.opt.absent", "ui.opt.expect", "ui.opt.expect-num", "ui.opt.json-expect", "ui.opt.json-expect-num", "ui.opt.keyword"},
	"hi": {"ui.opt.absent", "ui.opt.expect", "ui.opt.expect-num", "ui.opt.json-expect", "ui.opt.json-expect-num", "ui.opt.keyword"},
	"ur": {"ui.opt.absent", "ui.opt.expect", "ui.opt.expect-num", "ui.opt.json-expect", "ui.opt.json-expect-num", "ui.opt.keyword"},
}

// looksEnglish reports whether a text is mostly English words.
func looksEnglish(v string) bool {
	s := codeOrOption.ReplaceAllString(v, "")
	letters, latin := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if r < 0x250 {
				latin++
			}
		}
	}
	stops := 0
	for _, w := range englishWord.FindAllString(s, -1) {
		if stopWords[strings.ToLower(w)] {
			stops++
		}
	}
	return letters > 0 && latin*10 > letters*8 && stops >= 2
}

// A text that differs from the English one but is still written in
// English slips past TestFewTextsLeftInEnglish: it is an older English
// wording that was never translated. In a catalog written in another
// script, such a text is easy to recognise.
func TestNoOldEnglishInOtherScripts(t *testing.T) {
	en := catalogs["en"]
	for _, code := range []string{"zh", "zh-TW", "ja", "ko", "ru", "ar", "ur", "hi", "bn"} {
		known := map[string]bool{}
		for _, k := range staleEnglishKnown[code] {
			known[k] = true
			if v := catalogs[code][k]; !looksEnglish(v) {
				t.Errorf("%s: %s is translated now; remove it from staleEnglishKnown", code, k)
			}
		}
		var found []string
		for k, v := range catalogs[code] {
			if v != en[k] && !known[k] && looksEnglish(v) {
				found = append(found, k)
			}
		}
		sort.Strings(found)
		for _, k := range found {
			t.Errorf("%s: %s is still in English (an older wording): %q", code, k, catalogs[code][k])
		}
	}
}
