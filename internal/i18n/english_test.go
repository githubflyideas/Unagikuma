package i18n

import (
	"strings"
	"testing"
	"unicode"
)

// englishBudget is how many texts in each catalog may still read exactly
// as in English. What is left are words the language really shares with
// English (Status, Monitor, Port, Token), brand names (Slack, Redis) and
// city names; a new untranslated text pushes the count over the budget
// and fails here. Lower a number when a catalog gets better, never raise
// it without checking each new identical text is right in that language.
// de is 108: "Gateway" on the Internet gateway tab is the ordinary German term.
var englishBudget = map[string]int{
	"ar": 22, "bn": 30, "de": 108, "es": 52, "fr": 106, "hi": 30, "id": 102, "ja": 29,
	"ko": 27, "pt": 70, "ru": 33, "ur": 27, "vi": 54, "zh-TW": 20, "zh": 20,
}

func TestFewTextsLeftInEnglish(t *testing.T) {
	en := catalogs["en"]
	for _, l := range langs {
		if l.Code == "en" {
			continue
		}
		budget, ok := englishBudget[l.Code]
		if !ok {
			t.Errorf("%s: no budget for texts left in English", l.Code)
			continue
		}
		var same []string
		for k, v := range catalogs[l.Code] {
			if en[k] == v && strings.IndexFunc(v, unicode.IsLetter) >= 0 {
				same = append(same, k)
			}
		}
		if len(same) > budget {
			t.Errorf("%s: %d texts read as in English, budget %d: translate the new ones (%s)", l.Code, len(same), budget, strings.Join(same, ", "))
		}
	}
}
