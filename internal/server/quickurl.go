package server

import (
	"net"
	"net/url"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/config"
)

// quickScheme says what a connection address with this scheme is checked
// as: the type, its port where that is not the type's own, and the option
// its path or a parameter of its query stands for.
type quickScheme struct {
	typ, port string
	tls       bool
	path      string   // the option the path sets, "" for none
	query     []string // the parameters that set the same option, before the path
}

var quickSchemes = map[string]quickScheme{
	"ping": {typ: "PING"}, "icmp": {typ: "PING"}, "tcp": {typ: "TCP"}, "udp": {typ: "UDP"}, "dns": {typ: "DNS"}, "ntp": {typ: "NTP"}, "snmp": {typ: "SNMP"},
	"mysql": {typ: "MYSQL", path: "database"}, "mariadb": {typ: "MYSQL", path: "database"},
	"postgres": {typ: "POSTGRES", path: "database"}, "postgresql": {typ: "POSTGRES", path: "database"},
	"sqlserver": {typ: "MSSQL", path: "database", query: []string{"database", "databaseName"}}, "mssql": {typ: "MSSQL", path: "database", query: []string{"database", "databaseName"}},
	"oracle": {typ: "ORACLE", path: "service"},
	"redis":  {typ: "REDIS"}, "rediss": {typ: "REDIS", tls: true},
	"mongodb": {typ: "MONGODB", path: "database", query: []string{"authSource"}}, "mongodb+srv": {typ: "MONGODB"},
	"amqp": {typ: "AMQP", path: "vhost"}, "amqps": {typ: "AMQP", path: "vhost", port: "5671", tls: true},
	"mqtt": {typ: "MQTT"}, "mqtts": {typ: "MQTT", port: "8883", tls: true}, "kafka": {typ: "KAFKA"},
	"ws": {typ: "WEBSOCKET", path: "path"}, "wss": {typ: "WEBSOCKET", path: "path", port: "443", tls: true},
	"smtp": {typ: "SMTP"}, "smtps": {typ: "SMTP", port: "465", tls: true}, "ssh": {typ: "SSH"}, "sftp": {typ: "SFTP"},
	"grpc": {typ: "GRPC"}, "grpcs": {typ: "GRPC", tls: true},
	"ftp": {typ: "TCP", port: "21"}, "telnet": {typ: "TCP", port: "23"}, "ldap": {typ: "TCP", port: "389"}, "ldaps": {typ: "TCP", port: "636", tls: true},
	"imap": {typ: "TCP", port: "143"}, "imaps": {typ: "TCP", port: "993", tls: true}, "pop3": {typ: "TCP", port: "110"}, "pop3s": {typ: "TCP", port: "995", tls: true},
	"smb": {typ: "TCP", port: "445"}, "rtsp": {typ: "TCP", port: "554"}, "rdp": {typ: "TCP", port: "3389"}, "vnc": {typ: "TCP", port: "5900"},
}

// quickAccounts are the types that sign in with user= and password=. The
// account of an address for any other type is left out: the check would
// not use it.
var quickAccounts = map[string]bool{"MYSQL": true, "POSTGRES": true, "MSSQL": true, "ORACLE": true, "REDIS": true, "MONGODB": true, "AMQP": true, "MQTT": true, "KAFKA": true, "SMTP": true, "SFTP": true}

// quickURL reads a connection address, the way a program's own settings
// hold it: mysql://user:password@db.lan:3306/app. An error never repeats
// the address: it may hold a password.
func quickURL(target string) (typ, host string, opts []config.Opt, err error) {
	target = strings.TrimPrefix(target, "jdbc:")
	scheme, rest, _ := strings.Cut(target, "://")
	scheme = strings.ToLower(scheme)
	sc, ok := quickSchemes[scheme]
	if !ok {
		return "", "", nil, quickErr("%s is not known here; write the type and the address, such as %s", scheme+"://", "tcp 10.0.0.5:9000")
	}
	if i := strings.Index(rest, ";"); i >= 0 && sc.typ == "MSSQL" { // jdbc:sqlserver://host:1433;databaseName=app
		rest = rest[:i] + "?" + strings.ReplaceAll(rest[i+1:], ";", "&")
	}
	where := rest
	if i := strings.IndexAny(where, "/?"); i >= 0 {
		where = where[:i]
	}
	if scheme == "mongodb+srv" || strings.Contains(where[strings.LastIndex(where, "@")+1:], ",") {
		return "", "", nil, quickErr("write one server per line, such as %s", strings.ToLower(sc.typ)+" 10.0.0.5")
	}
	u, perr := url.Parse(scheme + "://" + rest)
	if perr != nil || u.Hostname() == "" {
		return "", "", nil, quickErr("%s: invalid value; a valid example is %s", "target", scheme+"://10.0.0.5")
	}
	port := u.Port()
	if port == "" {
		port = sc.port
	}
	if host = u.Hostname(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	set := func(k, v string) {
		if v != "" {
			opts = append(opts, config.Opt{Key: k, Value: v})
		}
	}
	q := u.Query()
	if quickAccounts[sc.typ] {
		pw, _ := u.User.Password()
		user := u.User.Username()
		if user == "" && pw == "" { // as jdbc writes them
			user, pw = q.Get("user"), q.Get("password")
		}
		set("user", user)
		set("password", pw)
	}
	if sc.tls {
		set("tls", "yes")
	}
	if sc.path != "" {
		v := ""
		for _, k := range sc.query {
			if v == "" {
				v = q.Get(k)
			}
		}
		switch {
		case v != "":
		case sc.path == "path":
			if v = u.EscapedPath(); u.RawQuery != "" {
				v += "?" + u.RawQuery
			}
		default:
			v = strings.TrimPrefix(u.Path, "/")
		}
		if v != "/" {
			set(sc.path, v)
		}
	}
	return sc.typ, host, opts, nil
}
