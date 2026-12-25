# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Selbst gehostetes Monitoring in einer Datei.** Lass es auf einem Rechner laufen. Nimm später weitere Rechner dazu, und es wird ein Cluster. Dasselbe Programm, nichts zu migrieren.

Der Name ist u(ptime) + nagi(os) + kuma (Uptime Kuma). Es ist für Leute, die ihre eigenen Websites und Server betreiben und sofort wissen wollen, wenn etwas ausfällt – ohne Alarmflut.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · **Deutsch** · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Live-Demo (nur lesen, Beispieldaten)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Unagikuma starten, den Browser öffnen, die Monitorliste ansehen](docs/images/tour-v3939.gif)

![Die Monitorliste eines Clusters mit fünf Standorten: was Los Angeles, München, Tokio, Paris und Singapur jeweils sehen](docs/images/screen-monitors.png)

![Die Übersicht: zuerst die Probleme, dann alle Monitore und was Aufmerksamkeit braucht](docs/images/screen-overview.png)

## Warum Unagikuma

- **Herunterladen, starten, Browser öffnen.** Kein Installer und kein Konto bei einem Cloud-Dienst.
- **Eine Datei, sonst nichts zu installieren.** Läuft unter Linux, macOS, Windows und FreeBSD. Kein Node.js, kein Docker und kein separater Datenbankserver (der Speicher ist eingebaut); unter Windows läuft es mit `unagikuma service install` als Dienst.
- **Mehrere Orte, eine Sicht.** Weitere Rechner hinzufügen, und es wird ein Cluster: eine gemeinsame Konfiguration, jeder Standort prüft selbst und zeigt, was die anderen sehen.
- **Änderungen mit Netz und doppeltem Boden.** Jede Konfigurationsänderung ist eine Version. Sie lässt sich mit der aktuellen vergleichen, und jede frühere Version kann wiederhergestellt werden; das Wiederherstellen ist selbst eine neue Version.
- **Jede Änderung ist protokolliert.** Das Audit-Log zeigt, wer was geändert hat, vorher und nachher; die Hash-Kette verrät, ob ein Eintrag verändert wurde. Zum Lesen ist eine Registrierung nötig.
- **35 Monitor-Typen.** HTTP, TCP, UDP, Ping, DNS, NTP, SNMP, Syslog, Push, Skriptprüfungen, Docker, gRPC, Redis, PostgreSQL, MySQL, Domain-Ablauf und Dienstprüfungen für SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP und RADIUS. Ein Monitor kann auch einen Systemdienst beobachten, einen von Hand gesetzten Status halten oder andere Monitore verbinden.
- **HTTPS ohne Reverse Proxy.** Einstellungen › HTTPS liefert die Konsole per TLS auf demselben Port: selbstsigniertes Zertifikat (ein Jahr, automatische Erneuerung) oder eigenes PEM, kostenlos; automatische Let's-Encrypt-Zertifikate nach Registrierung. Klartext-HTTP kann auf HTTPS umleiten. Eine neue Installation startet mit dem selbstsignierten Zertifikat (dort herunterladen, um ihm auf Ihren Geräten zu vertrauen); eine bestehende behält ihre Einstellung, und `--http` sperrt Klartext-HTTP.
- **127 Wege, einen Alarm zu senden.** E-Mail, SMS und Sprachanrufe; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; und jeder Webhook. Jeder Kanal kann eine eigene Nachrichtenvorlage haben.
- **Sieht das ausgehandelte TLS.** Jede HTTPS- oder TLS-Prüfung zeigt die vereinbarte Version, Cipher-Suite, den Schlüsselaustausch und die Zertifikatssignatur, markiert schwache Einstellungen und vermerkt einen Post-Quanten-Schlüsselaustausch, wenn einer ausgehandelt wurde. Nichts einzuschalten.
- **Statusseiten**, damit Ihre Nutzer immer Bescheid wissen.
- **Einfacher Umstieg.** Monitore aus Uptime Kuma, Nagios, Checkmate oder Gatus übernehmen, in der Weboberfläche oder auf der Kommandozeile.
- **Beobachtet auch Zahlen.** Switch-Port-Verkehr und Temperaturen per SNMP (v3 inklusive), jeden Wert in einer JSON-Antwort, die Zahlen bekannter Anwendungen (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO und mehr, oder jede automatisch entdeckte Prometheus-/metrics-Seite), ein Redis-INFO-Feld oder eine Zahl aus einer SQL-Abfrage, mit Grenzen und Alarm bei plötzlicher Änderung.
- **Assertions, nicht nur an oder aus.** HTTP-, rohe TCP/UDP- und SNMP-Antworten nehmen bis zu sechs Inhalts-Assertions (Body, JSON-Pfade, Hex, Muster), all-or-any verbunden und als Zeilen im Editor gebaut; Wertgrenzen nehmen auch Bereiche und Gleichheit.
- **Einfach zu sichern.** Nur die Konfiguration herunterladen oder alles in einem verschlüsselten Archiv, und von derselben Seite wiederherstellen.
- **Kostenlos, durch Sponsoring ermöglicht.** Überwachung und Alarme laufen ohne Registrierung: 5 Administratorkonten, 500 Monitore einzeln (im Cluster 500 gemeinsame plus 50 eigene je Standort), 3 Knoten im Cluster (Master inklusive) sowie eigener Name, Logo und Statusseiten-Fußzeile. Bitten Sie den Autor um einen Registrierungscode, um mehr Monitore, Konten und Knoten, Kontorollen, das Audit-Log, automatische ACME-Zertifikate und das Behalten der sechzehn Farbthemen und zusätzlichen Stile freizuschalten. Eine Lizenz hebt die von ihr genannten Grenzen an und gibt nie weniger.
- **Themes und Stile.** Neunzehn Farbthemen, jedes hell und dunkel: Classic Indigo, Engineering Blue und Forest Green sind kostenlos (wie die voreingestellte Matcha-Palette und Landhaus); die anderen sechzehn und die drei anderen Stile lassen sich nur in diesem Browser-Tab ausprobieren (nichts wird gespeichert) und werden nach Registrierung behalten. Der Administrator wählt die Vorgaben der Installation, jedes Konto kann sein eigenes nutzen. Statusfarben behalten ihre Bedeutung.
- **Spricht Ihre Sprache.** Die Oberfläche gibt es in 16 Sprachen.

## Schnellstart

**1.** Laden Sie die Datei für Ihr System unter [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) herunter und entpacken Sie sie.

**2.** Starten:

```sh
./unagikuma
```

Unter Windows starten Sie `unagikuma.exe`.

Unter macOS ist die Datei noch nicht notarisiert; wurde das Archiv mit einem Browser geladen, wird der erste Start blockiert: einmal `xattr -d com.apple.quarantine ./unagikuma` ausführen, oder den Start einmal versuchen und dann unter Systemeinstellungen › Datenschutz & Sicherheit auf *Dennoch öffnen* klicken (bis macOS 14 genügt auch Rechtsklick im Finder und *Öffnen*). Mit `curl` oder `wget` geladene Archive tragen diese Markierung nicht und starten sofort.

**3.** Öffnen Sie https://localhost:8077 im Browser und legen Sie Ihr Administratorkonto an. Der Browser warnt einmal vor dem selbstsignierten Zertifikat; das ist zu erwarten.

**4.** Klicken Sie auf **Monitor hinzufügen**, geben Sie die Adresse einer Website ein – fertig.

> Sie öffnen es von einem anderen Rechner aus? Rufen Sie `https://<Server-Adresse>:8077` auf und geben Sie das **Einrichtungstoken** aus der Datei `setup-token` im Datenverzeichnis ein. Das Log sagt, wo die Datei liegt.

## Downloads prüfen

Jede Version veröffentlicht `SHA256SUMS` neben den Archiven, und die Prüfsummendatei selbst ist mit [cosign](https://docs.sigstore.dev) schlüssellos signiert (der Unterzeichner ist der Release-Workflow auf GitHub – es gibt keinen privaten Schlüssel, den man verlieren könnte). So prüfst du einen Download:

```sh
# 1. Die Signatur auf SHA256SUMS ist echt:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. Das heruntergeladene Archiv stimmt mit den signierten Prüfsummen überein:
sha256sum -c SHA256SUMS
```

Zu den Versionen gehört auch eine Software-Stückliste (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) mit den Go-Modulen, aus denen das Binary gebaut wurde; ihre Prüfsumme steht in der signierten `SHA256SUMS`.

## Ein Rechner, zwei Rechner, ein Cluster

- **Ein Rechner:** Datei starten, Monitor anlegen, fertig. Kein separater Datenbankserver und keine Agenten zu installieren.
- **Zwei Rechner:** einen Beitrittscode unter **Betriebsart** einfügen. Jeder Rechner prüft und alarmiert selbst; fällt einer aus, gehen die Alarme trotzdem raus.
- **Ein Cluster:** weitere Standorte, innerhalb der Knotengrenze Ihrer Lizenz (3 Knoten kostenlos, Master inklusive). Jeder Alarm zeigt, was jeder Standort sieht, damit du „überall down" von „nur von hier down" unterscheidest.
- **Konten:** Anmeldekonten gehören zu einem Rechner und werden nicht zwischen Rechnern kopiert. Legen Sie die Konten, die Sie brauchen, auf dem Standby an, bevor er übernehmen soll (**Einstellungen › Benutzer**).

![Ein ausgefallener Monitor mit dem Ergebnis jedes Standorts](docs/images/screen-site-view.png)

## Keine Alarmfluten

- **Eigenes Netz weg?** Eine Nachricht über das Netz, nicht eine pro Monitor.
- **Host ausgefallen?** Seine Dienste werden nicht einzeln gemeldet.
- **Ratenlimits mit Zusammenfassung.** Standardmäßig sendet ein Kanal höchstens 20 Nachrichten pro Minute, und eine Person bekommt höchstens 20 Alarme pro Minute; was zurückgehalten wird, kommt als eine Zusammenfassung, die jeden zurückgehaltenen Alarm auflistet. Nachrichten über das System selbst gehen immer raus.

## Umstieg von einem anderen Werkzeug

Öffne in der Weboberfläche **Konfiguration › Importieren**, wähle Uptime Kuma, Nagios, Checkmate oder Gatus, lade die Datei hoch, prüfe die Vorschau und füge sie hinzu.

![Import aus Uptime Kuma, Nagios, Checkmate oder Gatus in der Weboberfläche](docs/images/import.png)

Importierte Monitore starten pausiert: Nichts prüft oder alarmiert, bis Sie sie fortsetzen.

Oder auf der Kommandozeile: erst mit `--dry-run` ansehen (nichts wird geändert), dann denselben Befehl ohne ausführen.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate und Gatus: HTTP-, Port-, Ping- und DNS-Prüfungen werden mit ihren Einstellungen übernommen. Was sich nicht übernehmen lässt, wird mit dem Grund aufgelistet, und nur dieser Monitor bleibt draußen; der Rest wird importiert, und der Bericht nennt, was nicht mitkam.

## Passwort vergessen?

Auf dem Rechner, auf dem Unagikuma läuft:

```sh
./unagikuma reset-password admin
```

Geben Sie das neue Passwort zweimal ein (es wird nicht angezeigt). Mit `--generate` bekommen Sie stattdessen ein zufälliges.


## Alarme, Kontakte und Listen-Adresse

- E-Mail/SMS nur an aktive Kontakte. Der Kanal-Test nutzt dieselbe Liste.
- Fehlgeschlagene Benachrichtigungen werden einige Male wiederholt (`notify.channel-retries=0` schaltet das ab). Sonden-Retries sind getrennt.
- Eine neue Installation liefert die UI per selbstsigniertem HTTPS (oft `:8077`); eine bestehende behält ihre Einstellung. `--http` sperrt Klartext-HTTP, `--tls-cert`/`--tls-key` Ihr eigenes Zertifikat. Agenten nutzen gepinntes TLS auf demselben Port.

## Mehr erfahren

- [Benutzerhandbuch (auf Englisch)](docs/manual.md) — alles Weitere, Schritt für Schritt
- [Änderungsprotokoll](CHANGELOG.md)

## Lizenz

Unagikuma Source-Available License 1.0, siehe [LICENSE](LICENSE). Der Produktiveinsatz ist innerhalb der kostenlosen Grenzen (5 Administratorkonten; einzeln 500 Monitore, im Cluster 500 gemeinsame plus 50 eigene je Standort; 3 Knoten im Cluster) frei, ohne sie zu umgehen und nicht als Dienst für andere; darüber hinaus ist eine kommerzielle Lizenz nötig. Sie wird nie Open Source: Es gibt kein Änderungsdatum. Wer sie als gehostetes, verwaltetes, eingebettetes, OEM- oder White-Label-Produkt an andere weitergibt, braucht eine schriftliche Vereinbarung. Versionen bis v2.6.37 wurden unter der Apache License 2.0 und v2.7.0 bis v3.1.5 unter der Business Source License 1.1 veröffentlicht; sie bleiben unter der Lizenz, mit der sie erschienen sind.
