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
// (+2 each: the product names SQL Server and Oracle; two-factor adds "Code"
// to de +2 and fr +2.)
var englishBudget = map[string]int{
	"ar": 24, "bn": 32, "de": 111, "es": 54, "fr": 110, "hi": 32, "id": 104, "ja": 31,
	"ko": 29, "pt": 72, "ru": 35, "ur": 29, "vi": 56, "zh-TW": 22, "zh": 22,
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
