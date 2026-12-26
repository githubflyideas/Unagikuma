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
// to de +2 and fr +2; the Settings tab "Buy me a coffee" is that exact English
// name in every language, +1 each; the settings groups "Cluster" (de, fr, pt)
// and "Contacts" and "Notifications" (fr) are spelled as in English.)
var englishBudget = map[string]int{
	"ar": 25, "bn": 31, "de": 109, "es": 50, "fr": 101, "hi": 31, "id": 102, "ja": 30,
	"ko": 28, "pt": 68, "ru": 34, "ur": 29, "vi": 54, "zh-TW": 22, "zh": 22,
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
