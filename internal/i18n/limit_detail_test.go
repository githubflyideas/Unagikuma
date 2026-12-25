package i18n

import "testing"

// The licence limits are what a new user meets first: they are read in the
// reader's language, not as a line of English in a translated page.
func TestLimitDiagnosticsTranslated(t *testing.T) {
	for in, want := range map[string]string{
		"this change would raise the number of monitors to 501, past this installation's limit of 500; to register, please contact the author (Settings › Registration)":                                 "监控项将达到 501 个，超过上限 500 个。如需注册或提高上限，请联系作者（设置 › 注册）。",
		"this change would raise the number of shared monitors to 501, past this licence's limit of 500; for a larger limit, please contact the author (Settings › Registration)":                        "共享监控项将达到 501 个，超过上限 500 个。如需注册或提高上限，请联系作者（设置 › 注册）。",
		"this site's own configuration would raise the number of this site's own monitors to 51, past this installation's limit of 50; to register, please contact the author (Settings › Registration)": "加上本站自有配置，监控项将达到 51 个，超过上限 50 个。如需注册或提高上限，请联系作者（设置 › 注册）。",
		"this configuration has 5 nodes, past this installation's limit of 3 without a licence (the master counts); a licence is needed for more, please contact the author (Settings › Registration)":   "该配置有 5 个节点（含主节点），超过上限 3 个。如需注册或提高上限，请联系作者（设置 › 注册）。",
		"this configuration has 9 nodes, past this licence's limit of 8 (the master counts); a larger licence is needed for more, please contact the author (Settings › Registration)":                   "该配置有 9 个节点（含主节点），超过上限 8 个。如需注册或提高上限，请联系作者（设置 › 注册）。",
	} {
		if got := Detail("zh", in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
