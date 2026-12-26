package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// What people paste into the first box they see: addresses as a browser,
// a configuration file or a chat writes them. Each is the check it names,
// or is refused with what to write instead; nothing is taken in silently
// that cannot work.
func TestQuickTakesAddressesAsPasted(t *testing.T) {
	for line, want := range map[string]string{
		// As written before.
		"example.com": "PING example.com", "db.lan:5432": "TCP db.lan:5432", "10.1.1.1:ntp": "UDP 10.1.1.1:ntp", "[::1]:80": "TCP [::1]:80",
		// Web addresses, also without the scheme.
		"www.example.com": "HTTP https://www.example.com", "example.com/health": "HTTP https://example.com/health",
		"www.example.com/a?b=c": "HTTP https://www.example.com/a?b=c", "10.0.0.5:8080/metrics": "HTTP http://10.0.0.5:8080/metrics", "https 10.0.0.5:8080": "HTTP https://10.0.0.5:8080", "http example.com": "HTTP https://example.com", "http 10.0.0.5:8080": "HTTP http://10.0.0.5:8080",
		"HTTPS://Example.com": "HTTP https://Example.com",
		// The account of a web address goes where it is kept encrypted.
		"https://user:p%40ss@example.com/a": "HTTP https://example.com/a basic=user:p@ss", "https://token@example.com/": "HTTP https://example.com/ basic=token:",
		"https://${secret:who}@example.com/": "HTTP https://${secret:who}@example.com/",
		// Marks of a list, a sentence, a chat or a Chinese keyboard.
		"- https://example.com": "HTTP https://example.com", "* 10.0.0.5": "PING 10.0.0.5", "1. tcp db:22": "TCP db:22", "2) example.com": "PING example.com",
		"https://example.com,": "HTTP https://example.com", "10.0.0.5；": "PING 10.0.0.5", "<https://example.com>": "HTTP https://example.com",
		"`example.com:443`": "TCP example.com:443", `"https://example.com/a"`: "HTTP https://example.com/a",
		"https：//example.com／a": "HTTP https://example.com/a", "example。com：443": "TCP example.com:443",
		// Connection addresses.
		"mysql://root:pw@db.lan:3306/app":                     "MYSQL db.lan:3306 user=root password=pw database=app",
		"mariadb://db.lan":                                    "MYSQL db.lan",
		"postgres://app:p%40w@db.lan/app?sslmode=require":     "POSTGRES db.lan user=app password=p@w database=app",
		"postgresql://db.lan":                                 "POSTGRES db.lan",
		"jdbc:postgresql://db.lan:5432/app?user=a&password=b": "POSTGRES db.lan:5432 user=a password=b database=app",
		"sqlserver://sa:pw@db.lan:1433?database=app":          "MSSQL db.lan:1433 user=sa password=pw database=app",
		"jdbc:sqlserver://db.lan:1433;databaseName=app":       "MSSQL db.lan:1433 database=app",
		"oracle://sys:pw@db.lan:1521/ORCL":                    "ORACLE db.lan:1521 user=sys password=pw service=ORCL",
		"redis://:pw@cache.lan:6379/0":                        "REDIS cache.lan:6379 password=pw",
		"rediss://cache.lan":                                  "REDIS cache.lan tls=yes",
		"mongodb://a:b@m1:27017/admin":                        "MONGODB m1:27017 user=a password=b database=admin",
		"mongodb://a:b@m1/app?authSource=admin":               "MONGODB m1 user=a password=b database=admin",
		"amqp://guest:guest@mq:5672/":                         "AMQP mq:5672 user=guest password=guest",
		"amqp://a:b@mq/shop":                                  "AMQP mq user=a password=b vhost=shop",
		"amqps://mq":                                          "AMQP mq:5671 tls=yes",
		"mqtt://broker:1883":                                  "MQTT broker:1883", "mqtts://broker": "MQTT broker:8883 tls=yes",
		"kafka://k1:9092": "KAFKA k1:9092", "ws://a.example/ws": "WEBSOCKET a.example path=/ws", "wss://a.example/ws?v=1": "WEBSOCKET a.example:443 tls=yes path=/ws?v=1",
		"smtp://mail.example.com:587": "SMTP mail.example.com:587", "smtps://mail.example.com": "SMTP mail.example.com:465 tls=yes",
		"ssh://git@host:2222": "SSH host:2222", "sftp://a:b@files.example.com/": "SFTP files.example.com user=a password=b",
		"grpc://host:50051": "GRPC host:50051", "grpcs://host:443": "GRPC host:443 tls=yes",
		"tcp://host:80": "TCP host:80", "udp://host:53": "UDP host:53", "ping://host": "PING host", "dns://1.1.1.1": "DNS 1.1.1.1",
		"ftp://files.example.com": "TCP files.example.com:21", "ldap://dc1": "TCP dc1:389", "ldaps://dc1": "TCP dc1:636 tls=yes", "rdp://pc1": "TCP pc1:3389",
		"redis://[fd00::1]:6379": "REDIS [fd00::1]:6379", "redis://[fd00::1]": "REDIS fd00::1",
		// The type before an address that names it as well.
		"mysql mysql://root:pw@db.lan": "MYSQL db.lan user=root password=pw",
		// An option written on the line is kept, and wins.
		"rediss://cache.lan tls=no": "REDIS cache.lan tls=no",
	} {
		spec, err := quickRecord(line, map[string]bool{})
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		got := strings.TrimSpace(spec.Type + " " + spec.Target)
		for _, o := range spec.Opts {
			got += " " + o.Key + "=" + o.Value
		}
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", line, got, want)
		}
		if strings.Contains(spec.Name, "pw") || !config.ValidName(spec.Name) {
			t.Errorf("%s: name %q", line, spec.Name)
		}
	}
	for line, want := range map[string]string{
		"192.168.1.0/24":                  "network",
		"192.168.1.10 web01":              "web01",
		"https://a.com https://b.com":     "https://b.com",
		"https://a.com,https://b.com":     "not a valid",
		"a,b":                             "not a valid",
		"mongodb://a:b@m1:27017,m2:27017": "one server",
		"mongodb+srv://a:b@c0.example/x":  "one server",
		"foo://host":                      "foo://",
		"mysql redis://db.lan":            "redis://",
		"mysql://":                        "target",
		"mail.example.com:smtp":           "target",
		"mysql":                           "target",
		"host=db port=5432":               "target",
	} {
		spec, err := quickRecord(line, map[string]bool{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %+v, %v; want an error with %q", line, spec, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "a:b") {
			t.Errorf("%s: the password is in the error: %v", line, err)
		}
	}
}

// A name in another script gives no usable record name: the title keeps it.
func TestQuickKeepsAnAddressInAnotherScript(t *testing.T) {
	spec, err := quickRecord("https://例子.测试/路径", map[string]bool{})
	if err != nil || spec.Name != "http" || len(spec.Opts) != 1 || spec.Opts[0].Key != "title" || spec.Opts[0].Value != "例子.测试" {
		t.Fatalf("%+v %v", spec, err)
	}
}

// The first box answers in the reader's language, skips what is not a
// line of its own, and reads many lines at once.
func TestQuickAddLines(t *testing.T) {
	e := newEnv(t, "$FILE revision=2026010101\nweb IN HTTP https://example.com\n", nil)
	e.setup()
	var out struct {
		Records []struct{ Name, Type, Target string }
		Errors  []struct {
			Line int
			Msg  string
		}
	}
	text := "# servers\n; old\n\nexample.org\n192.168.1.10 web01\nudp host:foo\nweb.example.com name=web\nping a.example loss=abc\nredis cache\nredis cache\n"
	if st := e.do("POST", "/api/v1/quickadd/parse", map[string]any{"text": text}, &out, "Accept-Language", "zh"); st != 200 {
		t.Fatal(st)
	}
	if len(out.Records) != 3 || out.Records[1].Name == out.Records[2].Name {
		t.Errorf("records: %+v", out.Records)
	}
	lines := map[int]string{}
	for _, x := range out.Errors {
		lines[x.Line] = x.Msg
		if !strings.ContainsFunc(x.Msg, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
			t.Errorf("line %d is not in Chinese: %s", x.Line, x.Msg)
		}
	}
	for _, n := range []int{5, 6, 7, 8} {
		if lines[n] == "" {
			t.Errorf("line %d is not refused: %v", n, lines)
		}
	}
	if len(lines) != 4 {
		t.Errorf("errors: %v", lines)
	}
}

// A pasted connection address becomes a monitor whose password is kept
// encrypted, so nothing warns of a clear text that is not there.
func TestQuickAddKeepsThePasswordEncrypted(t *testing.T) {
	e := newEnv(t, "$FILE revision=2026010101\n", nil)
	e.setup()
	var out struct {
		Records []struct {
			Name, Type, Target string
			Opts               map[string]string
			Warnings           []string
		}
		Errors []any
	}
	e.do("POST", "/api/v1/quickadd/parse", map[string]any{"text": "mysql://root:S3cret-word@127.0.0.1:3399/app"}, &out)
	if len(out.Records) != 1 || len(out.Records[0].Warnings) != 0 {
		t.Fatalf("%+v", out)
	}
	r := out.Records[0]
	if c := e.do("POST", "/api/v1/monitors", map[string]any{"record": map[string]any{"name": r.Name, "type": r.Type, "target": r.Target, "opts": r.Opts}, "encrypt_credentials": true}, nil); c != 200 && c != 201 {
		t.Fatal(c)
	}
	if text := e.app.Config().Text; strings.Contains(text, "S3cret-word") || !strings.Contains(text, "password=${secret:") {
		t.Fatalf("the configuration:\n%s", text)
	}
}

// One request reads a bounded number of lines, however long the text is,
// and says where it stopped.
func TestQuickAddLinesAreBounded(t *testing.T) {
	e := newEnv(t, "$FILE revision=2026010101\n", nil)
	e.setup()
	var out struct {
		Records []struct{ Name string }
		Errors  []struct {
			Line int
			Msg  string
		}
	}
	start := time.Now()
	e.do("POST", "/api/v1/quickadd/parse", map[string]any{"text": strings.Repeat("a b\nexample.com\n", 50_000)}, &out)
	if n := len(out.Records) + len(out.Errors); n != quickMaxLines+1 || out.Errors[len(out.Errors)-1].Line != quickMaxLines+1 {
		t.Fatalf("%d answers", n)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("took %v", took)
	}
}

// More monitors than the installation may have are named before the first
// one is added.
func TestQuickAddNamesTheLimit(t *testing.T) {
	conf := "$FILE revision=2026010101\n"
	for i := range 495 {
		conf += fmt.Sprintf("m%d IN MANUAL status=up\n", i)
	}
	e := newEnv(t, conf, nil)
	e.setup()
	ask := func(n int) (records, errs int, msg string) {
		var out struct {
			Records []struct{ Name string }
			Errors  []struct {
				Line int
				Msg  string
			}
		}
		text := ""
		for i := range n {
			text += fmt.Sprintf("10.0.0.%d\n", i+1)
		}
		e.do("POST", "/api/v1/quickadd/parse", map[string]any{"text": text}, &out, "Accept-Language", "zh")
		if len(out.Errors) > 0 {
			msg = out.Errors[0].Msg
		}
		return len(out.Records), len(out.Errors), msg
	}
	if r, n, msg := ask(5); r != 5 || n != 0 {
		t.Fatalf("within the limit: %d %d %s", r, n, msg)
	}
	if r, n, msg := ask(9); r != 9 || n != 1 || !strings.Contains(msg, "500") || !strings.Contains(msg, "504") || strings.Contains(msg, "limit") {
		t.Fatalf("past the limit: %d %d %s", r, n, msg)
	}
}

// A token that stands alone in an address (https://token@host) is the
// login as much as a user with a password is.
func TestLoginInAnAddressBecomesAnOption(t *testing.T) {
	for line, want := range map[string][2]string{
		"https://ghp_secretToken@api.example.com/health": {"https://api.example.com/health", "ghp_secretToken:"},
		"https://me:s3cret%2F1@api.example.com/health":   {"https://api.example.com/health", "me:s3cret/1"},
		"https://api.example.com/@me?mail=a@b.example":   {"https://api.example.com/@me?mail=a@b.example", ""},
		"https://api.example.com/health basic=me:other":  {"https://api.example.com/health", "me:other"},
	} {
		spec, err := quickRecord(line, map[string]bool{})
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		basic := ""
		for _, o := range spec.Opts {
			if o.Key == "basic" {
				basic = o.Value
			}
		}
		if spec.Target != want[0] || basic != want[1] {
			t.Errorf("%s: target %q and basic %q, want %q and %q", line, spec.Target, basic, want[0], want[1])
		}
	}
	// What the form shows of a stored login, and a reference, are no login.
	for _, target := range []string{"https://***@api.example.com/", "https://${secret:tok}@api.example.com/", "https://@api.example.com/"} {
		if got, opts := loginToOption("HTTP", target, nil); got != target || len(opts) != 0 {
			t.Errorf("%s becomes %s %v", target, got, opts)
		}
	}
}
