package importer

import (
	"bytes"
	"mime/multipart"
	"strings"
	"testing"
)

func TestNagiosUpload(t *testing.T) {
	host := NagiosPart{"server.cfg", []byte("define host {\n host_name db1\n address 192.0.2.4\n hostgroups db\n}\n")}
	service := NagiosPart{"service.cfg", []byte("define service {\n use base\n hostgroup_name db\n service_description HTTP\n check_command web\n}\n")}
	defs := NagiosPart{"defs.cfg", []byte("define command {\n command_name web\n command_line $USER1$/check_http -H $HOSTADDRESS$\n}\ndefine service {\n name base\n register 0\n}\n")}
	upload := func(parts ...NagiosPart) (*Result, error) {
		t.Helper()
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for _, p := range parts {
			f, err := w.CreateFormFile("files", p.Path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(p.Data); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return NagiosUpload(b.Bytes(), w.FormDataContentType(), nil, Options{Now: testNow})
	}
	a, err := upload(service, defs, host)
	if err != nil || a.Monitors != 2 || !strings.Contains(a.Text, "IN HTTP http://192.0.2.4/") || !strings.Contains(a.Text, "parent=db1") {
		t.Fatalf("joint import: %v %+v", err, a)
	}
	b, err := upload(host, service, defs)
	if err != nil || a.Text != b.Text {
		t.Fatalf("order changed result: %v", err)
	}
	if r, err := upload(service); err != nil || r.Monitors != 0 || !r.Blocked || !strings.Contains(r.Report(ReportOptions{}), "base") || !strings.Contains(r.Report(ReportOptions{}), "db") {
		t.Fatalf("missing references: %v %+v", err, r)
	}
	if r, err := upload(host, service); err != nil || !strings.Contains(r.Text, "command web is not defined") {
		t.Fatalf("missing command: %v %+v", err, r)
	}
	if _, err := upload(host, service, defs, NagiosPart{"copy.cfg", service.Data}); err == nil || !strings.Contains(err.Error(), "copy.cfg") {
		t.Fatalf("duplicate service: %v", err)
	}
	conflict := NagiosPart{"other.cfg", bytes.Replace(host.Data, []byte(".4"), []byte(".5"), 1)}
	if _, err := upload(host, conflict); err == nil || !strings.Contains(err.Error(), "other.cfg") || !strings.Contains(err.Error(), "server.cfg") {
		t.Fatalf("conflict: %v", err)
	}
	if r, err := upload(host, NagiosPart{"bad.cfg", []byte("define service {\n")}); err != nil || !strings.Contains(r.Report(ReportOptions{}), "bad.cfg, line 1") {
		t.Fatalf("location: %v %+v", err, r)
	}
	if r, err := upload(host, host, service, defs); err != nil || r.Monitors != 2 {
		t.Fatalf("same file twice: %v %+v", err, r)
	}
	if _, err := upload(); err == nil {
		t.Fatal("empty upload accepted")
	}
	if _, err := NagiosUpload(host.Data, "multipart/form-data", nil, Options{}); err == nil {
		t.Fatal("missing boundary accepted")
	}
	if r, err := NagiosUpload(host.Data, "text/plain", nil, Options{}); err != nil || r.Monitors != 1 {
		t.Fatalf("legacy body: %v", err)
	}
}
