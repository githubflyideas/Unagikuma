# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Noch ein Werkzeug zur Verfügbarkeitsprüfung: u(ptime) + nagi(os) + kuma(Uptime Kuma).**

**Das Beste aus beiden Welten:** eine Datei auf einem Rechner läuft sofort; willst du mehr, nimm weitere Rechner dazu, und es wird ein Cluster. Dasselbe Programm, nichts zu migrieren.

Einfaches, selbst gehostetes Monitoring: Sie wissen sofort, wenn Ihre Websites oder Server ausfallen – ohne Alarmflut.

[English](README.md) · [中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · **Deutsch** · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md)

**▶ [Live-Demo (nur lesen, Beispieldaten)](https://githubflyideas.github.io/Unagikuma/)**

![Die Monitorliste eines Clusters mit fünf Standorten: was Los Angeles, München, Tokio, Paris und Singapur jeweils sehen](docs/images/screen-monitors.png)

## Warum Unagikuma

- **In etwa 30 Sekunden startklar.** Eine Datei herunterladen, starten, Browser öffnen.
- **Eine Datei, sonst nichts zu installieren.** Läuft unter Linux, macOS, Windows und FreeBSD. Kein Node.js, kein Docker und keine Datenbank nötig; unter Windows läuft es mit `unagikuma service install` als Dienst.
- **Mehrere Orte, eine Sicht.** Weitere Rechner hinzufügen, und es wird ein Cluster: eine gemeinsame Konfiguration, jeder Standort prüft selbst und zeigt, was die anderen sehen.
- **Änderungen mit Netz und doppeltem Boden.** Jede Konfigurationsänderung ist eine Version. Sie lässt sich mit der aktuellen vergleichen, und jede frühere Version kann wiederhergestellt werden; das Wiederherstellen ist selbst eine neue Version.
- **Jede Änderung ist protokolliert.** Das Audit-Log zeigt, wer was geändert hat, vorher und nachher; die Hash-Kette verrät, ob ein Eintrag verändert wurde. Zum Lesen ist eine Registrierung nötig.
- **Prüft, was zählt.** Websites, Server, Ports, Ping, DNS, SSL-Zertifikate und den Ablauf von Domains.
- **Alarme dort, wo Sie ohnehin sind.** E-Mail, Telegram, Slack, Discord, Feishu, DingTalk, WeCom, Webhooks und mehr.
- **Statusseiten**, damit Ihre Nutzer immer Bescheid wissen.
- **Einfacher Umstieg.** Monitore aus Uptime Kuma, Nagios, Checkmate oder Gatus übernehmen, in der Weboberfläche oder auf der Kommandozeile.
- **Spricht Ihre Sprache.** Die Oberfläche gibt es in 15 Sprachen.

## Schnellstart

**1.** Laden Sie die Datei für Ihr System unter [Releases](https://github.com/githubflyideas/Unagikuma/releases/latest) herunter und entpacken Sie sie.

**2.** Starten:

```sh
./unagikuma
```

Unter Windows starten Sie `unagikuma.exe`.

**3.** Öffnen Sie http://localhost:8077 im Browser und legen Sie Ihr Administratorkonto an.

**4.** Klicken Sie auf **Monitor hinzufügen**, geben Sie die Adresse einer Website ein – fertig.

> Sie öffnen es von einem anderen Rechner aus? Rufen Sie `http://<Server-Adresse>:8077` auf und geben Sie das **Einrichtungstoken** ein, das das Programm beim ersten Start angezeigt hat.

## Ein Rechner, zwei Rechner, ein Cluster

- **Ein Rechner:** Datei starten, Monitor anlegen, fertig. Keine Datenbank, keine Agenten.
- **Zwei Rechner:** einen Beitrittscode unter **Betriebsart** einfügen. Jeder Rechner prüft und alarmiert selbst; fällt einer aus, gehen die Alarme trotzdem raus.
- **Ein Cluster:** beliebig viele Standorte. Jeder Alarm zeigt, was jeder Standort sieht, damit du „überall down" von „nur von hier down" unterscheidest.
- **Konten:** Anmeldekonten gehören zu einem Rechner und werden nicht zwischen Rechnern kopiert. Legen Sie die Konten, die Sie brauchen, auf dem Standby an, bevor er übernehmen soll (**Einstellungen › Benutzer**).

![Ein ausgefallener Monitor mit dem Ergebnis jedes Standorts](docs/images/screen-site-view.png)

## Keine Alarmfluten

- **Eigenes Netz weg?** Eine Nachricht über das Netz, nicht eine pro Monitor.
- **Host ausgefallen?** Seine Dienste werden nicht einzeln gemeldet.
- **Höchstens drei Alarme pro Minute und Kanal;** der Rest kommt als eine Zusammenfassung. Entwarnungen gehen immer sofort raus.

## Umstieg von einem anderen Werkzeug

Öffne in der Weboberfläche **Konfiguration › Importieren**, wähle Uptime Kuma, Nagios, Checkmate oder Gatus, lade die Datei hoch, prüfe die Vorschau und füge sie hinzu.

![Import aus Uptime Kuma, Nagios, Checkmate oder Gatus in der Weboberfläche](docs/images/import.png)

Oder auf der Kommandozeile: erst mit `--dry-run` ansehen (nichts wird geändert), dann denselben Befehl ohne ausführen.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate und Gatus: HTTP-Prüfungen werden übernommen. Was sich nicht genau übernehmen lässt, wird aufgelistet und stoppt den Import, damit nichts halb übernommen wird.

## Passwort vergessen?

Auf dem Rechner, auf dem Unagikuma läuft:

```sh
./unagikuma reset-password admin
```

Geben Sie das neue Passwort zweimal ein (es wird nicht angezeigt). Mit `--generate` bekommen Sie stattdessen ein zufälliges.


## Alarme, Kontakte und Listen-Adresse

- E-Mail/SMS nur an aktive Kontakte. Der Kanal-Test nutzt dieselbe Liste.
- Fehlgeschlagene Benachrichtigungen werden einige Male wiederholt (`notify.channel-retries=0` schaltet das ab). Sonden-Retries sind getrennt.
- Die UI nutzt standardmäßig HTTP ohne TLS. TLS-Reverse-Proxy oder `--tls-cert`/`--tls-key` empfohlen. Agenten nutzen gepinntes TLS auf demselben Port.

## Mehr erfahren

- [Benutzerhandbuch (auf Englisch)](docs/manual.md) — alles Weitere, Schritt für Schritt
- [Änderungsprotokoll](CHANGELOG.md)

## Lizenz

Unagikuma Source-Available License 1.0, siehe [LICENSE](LICENSE). Der Produktiveinsatz ist innerhalb der kostenlosen Grenzen (5 Konten; einzeln 300 Monitore, im Cluster 300 gemeinsame plus 30 eigene je Standort; 3 Knoten im Cluster) frei, ohne sie zu umgehen und nicht als Dienst für andere; darüber hinaus ist eine kommerzielle Lizenz nötig. Sie wird nie Open Source: Es gibt kein Änderungsdatum. Wer sie als gehostetes, verwaltetes, eingebettetes, OEM- oder White-Label-Produkt an andere weitergibt, braucht eine schriftliche Vereinbarung. Versionen bis v2.6.37 wurden unter der Apache License 2.0 und v2.7.0 bis v3.1.5 unter der Business Source License 1.1 veröffentlicht; sie bleiben unter der Lizenz, mit der sie erschienen sind.
