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
var staleEnglishKnown = map[string][]string{}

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

var wordRe = regexp.MustCompile(`[\p{L}\p{M}]+(?:-[\p{L}\p{M}]+)*`)

func words(v string) []string {
	return wordRe.FindAllString(strings.ToLower(codeOrOption.ReplaceAllString(v, " ")), -1)
}

// tuForms only occur when the reader is addressed as tú. The Spanish
// catalog speaks to the reader as usted, as the AWS and Microsoft consoles do.
var tuForms = map[string]bool{
	"tú": true, "tu": true, "tus": true, "ti": true, "contigo": true, "te": true,
	"puedes": true, "tienes": true, "quieres": true, "necesitas": true, "debes": true,
	"sabes": true, "estás": true, "eres": true, "haces": true, "vuelves": true, "usas": true,
	"asegúrate": true, "regístrate": true, "inténtalo": true, "cámbialo": true,
	"pruébalo": true, "hazlo": true, "elígelo": true, "descárgalo": true,
	"actualízalo": true, "envíalos": true, "ábrelo": true, "escríbelo": true,
}

func TestSpanishUsesUsted(t *testing.T) {
	for k, v := range catalogs["es"] {
		for _, w := range words(v) {
			if tuForms[w] {
				t.Errorf("es %s addresses the reader as tú (%q): %q", k, w, v)
			}
		}
	}
}

// europeanPortuguese are words a Brazilian reader would not use in a
// console; the catalog is Brazilian Portuguese, as the AWS, Google Cloud
// and Microsoft consoles are.
var europeanPortuguese = map[string]bool{
	"ficheiro": true, "ficheiros": true, "ecrã": true, "ecrãs": true,
	"utilizador": true, "utilizadores": true, "palavra-passe": true, "palavras-passe": true,
	"registo": true, "registos": true, "registar": true, "telemóvel": true,
	"partilhar": true, "partilhado": true, "partilhada": true, "partilhados": true, "partilhadas": true,
	"secção": true, "consola": true, "contacto": true, "contactos": true,
	"monitorização": true, "separador": true, "logótipo": true, "dezasseis": true,
	"controlo": true, "equipa": true, "introduza": true, "anfitrião": true, "contentor": true,
	"num": true, "numa": true, "definições": true, "guardar": true, "eliminar": true,
}

var estarAInfinitive = regexp.MustCompile(`\b(?:está|estão|estava|fica|continua) a \pL+[aei]r\b`)

func TestPortugueseIsBrazilian(t *testing.T) {
	for k, v := range catalogs["pt"] {
		for _, w := range words(v) {
			if europeanPortuguese[w] {
				t.Errorf("pt %s uses the European Portuguese %q: %q", k, w, v)
			}
		}
		if m := estarAInfinitive.FindString(v); m != "" {
			t.Errorf("pt %s uses the European progressive %q: %q", k, m, v)
		}
	}
}

// TestKoreanTerms keeps one Korean word per idea: 모니터링 for monitoring,
// 유지보수 for maintenance (점검 is a check), 무음 for an incident's silence
// (음소거 is a monitor's mute) and 리전 for a region, as AWS writes it.
func TestKoreanTerms(t *testing.T) {
	ko, en := catalogs["ko"], catalogs["en"]
	for k, v := range ko {
		if strings.Contains(v, "감시") {
			t.Errorf("ko %s says 감시; use 모니터링 or 모니터: %q", k, v)
		}
		src := strings.ToLower(en[k])
		if strings.Contains(src, "maintenance") && strings.Contains(v, "점검") {
			t.Errorf("ko %s calls maintenance 점검, which means a check here: %q", k, v)
		}
		if strings.Contains(src, "silence") && strings.Contains(v, "음소거") {
			t.Errorf("ko %s calls a silence 음소거, which is a mute here: %q", k, v)
		}
		if strings.Contains(src, "region") && !strings.Contains(src, "country") && strings.Contains(v, "지역") {
			t.Errorf("ko %s calls a region 지역; use 리전: %q", k, v)
		}
	}
}

// TestArabicScriptLetters keeps Urdu letters out of the Arabic catalog and
// Arabic letter forms out of the Urdu one: they look alike but sort,
// search and shape differently.
func TestArabicScriptLetters(t *testing.T) {
	check := func(code, bad, why string) {
		for k, v := range catalogs[code] {
			for _, r := range v {
				if strings.ContainsRune(bad, r) {
					t.Errorf("%s %s has %q (U+%04X): %s", code, k, r, r, why)
				}
			}
		}
	}
	check("ar", "یکہھپچگٹڈڑ", "a Persian or Urdu letter")
	check("ur", "يكهى", "the Arabic form; Urdu writes ی ک ہ")
}
