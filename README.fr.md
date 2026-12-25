# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Une supervision auto-hébergée dans un seul fichier.** Faites-la tourner sur une machine. Ajoutez d'autres machines plus tard et cela devient un cluster. Même programme, rien à migrer.

Le nom vient de u(ptime) + nagi(os) + kuma (Uptime Kuma). C'est pour les personnes qui gèrent leurs propres sites et serveurs et veulent le savoir dès que quelque chose tombe, sans être noyées sous les alertes.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · **Français** · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Démo en ligne (lecture seule, données d'exemple)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Lancer Unagikuma, ouvrir le navigateur, voir la liste des moniteurs](docs/images/tour-v3939.gif)

![La liste des sondes d'un cluster à cinq sites : ce que voit chacun](docs/images/screen-monitors.png)

![La vue d'ensemble : d'abord les problèmes, puis tous les moniteurs et ce qui demande attention](docs/images/screen-overview.png)

## Pourquoi Unagikuma

- **Téléchargez, lancez, ouvrez votre navigateur.** Pas d’installateur et pas de compte chez un service cloud.
- **Un seul fichier, rien d’autre à installer.** Fonctionne sous Linux, macOS, Windows et FreeBSD. Ni Node.js, ni Docker, ni serveur de base de données séparé (le stockage est intégré) ; sous Windows, `unagikuma service install` l’installe comme service.
- **Plusieurs lieux, une seule vue.** Ajoutez des machines et elles forment un cluster : une configuration partagée, chaque site vérifie de son côté et montre ce que voient les autres.
- **Des modifications avec filet.** Chaque modification de configuration est une version. Comparez-la à la version actuelle et restaurez n’importe quelle version antérieure ; la restauration est elle-même une nouvelle version.
- **Chaque modification est consignée.** Le journal d’audit indique qui a changé quoi, avant et après, et sa chaîne de hachages révèle si une entrée a été altérée. Sa lecture nécessite un enregistrement.
- **35 types de moniteur.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, vérifications par script, Docker, gRPC, Redis, PostgreSQL, MySQL, expiration de domaine, et des vérifications de service pour SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP et RADIUS. Un moniteur peut aussi surveiller un service système, garder un statut mis à la main ou combiner d’autres moniteurs.
- **HTTPS sans proxy inverse.** Paramètres › HTTPS sert la console en TLS sur le même port : certificat auto-signé (un an, renouvellement automatique) ou votre PEM, gratuit ; certificats automatiques Let's Encrypt après enregistrement. HTTP peut rediriger vers HTTPS. Une nouvelle installation démarre avec le certificat auto-signé (téléchargez-le là pour lui faire confiance sur vos appareils) ; une installation existante garde son réglage, et `--http` verrouille le HTTP en clair.
- **127 façons d’envoyer une alerte.** E-mail, SMS et appels vocaux ; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat ; PagerDuty, Jira Service Management, Datadog ; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise ; et tout webhook. Chaque canal peut avoir son propre modèle de message.
- **Voit le TLS négocié.** Chaque contrôle HTTPS ou TLS montre la version, la suite de chiffrement, l'échange de clés et la signature du certificat convenus, signale les réglages faibles et note un échange de clés post-quantique quand il est négocié. Rien à activer.
- **Des pages de statut** pour tenir vos utilisateurs informés.
- **Facile de changer.** Récupérez vos moniteurs depuis Uptime Kuma, Nagios, Checkmate ou Gatus, dans l'interface web ou en ligne de commande.
- **Surveille aussi les nombres.** Le trafic des ports de switch et les températures en SNMP (v3 inclus), toute valeur dans une réponse JSON, les nombres d’applications connues (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO et plus, ou toute page Prometheus /metrics découverte automatiquement), un champ Redis INFO ou un nombre renvoyé par une requête SQL, avec des limites et des alertes de changement soudain.
- **Des assertions, pas seulement en ligne ou hors ligne.** Les réponses HTTP, TCP/UDP brutes et SNMP acceptent jusqu’à six assertions de contenu (corps, chemins JSON, hex, motifs) jointes en tout-ou-un, construites en lignes dans l’éditeur ; les limites de valeur acceptent aussi plages et égalité.
- **Facile à sauvegarder.** Téléchargez la configuration seule ou tout dans une archive chiffrée, et restaurez depuis la même page.
- **Gratuit, soutenu par le parrainage.** La surveillance et les alertes fonctionnent sans enregistrement : 5 comptes administrateur, 500 moniteurs pour une installation seule (en cluster 500 partagés plus 50 dans la configuration propre de chaque site), 3 nœuds en cluster (maître inclus), et votre propre nom, logo et pied de page de statut. Demandez à l’auteur un code d’enregistrement pour débloquer davantage de moniteurs, de comptes et de nœuds, les rôles de compte, le journal d’audit, les certificats ACME automatiques, et la conservation des seize thèmes de couleur et des styles supplémentaires. Une licence relève les limites qu’elle indique et n’en donne jamais moins.
- **Thèmes et styles.** Dix-neuf thèmes de couleur, chacun en clair et en sombre : Classic Indigo, Engineering Blue et Forest Green sont gratuits (comme la palette Matcha par défaut et Campagne) ; les seize autres et les trois autres styles ne peuvent être essayés que dans cet onglet du navigateur (rien n'est enregistré) et sont conservés une fois enregistré. L'administrateur choisit les valeurs par défaut de l'installation et chaque compte peut utiliser les siennes. Les couleurs d'état gardent leur sens.
- **Parle votre langue.** L’interface existe en 16 langues.

## Démarrage rapide

**1.** Téléchargez le fichier correspondant à votre système depuis [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) et décompressez-le.

**2.** Lancez-le :

```sh
./unagikuma
```

Sous Windows, lancez `unagikuma.exe`.

Sous macOS le binaire n’est pas encore notarisé ; si l’archive a été téléchargée avec un navigateur, le premier lancement est bloqué : exécutez une fois `xattr -d com.apple.quarantine ./unagikuma`, ou tentez de le lancer puis cliquez sur *Ouvrir quand même* dans Réglages Système › Confidentialité et sécurité (jusqu’à macOS 14, un clic droit dans le Finder puis *Ouvrir* suffit aussi). Une archive récupérée avec `curl` ou `wget` ne porte pas cette marque et se lance directement.

**3.** Ouvrez https://localhost:8077 dans votre navigateur et créez votre compte administrateur. Le navigateur avertit une fois au sujet du certificat auto-signé ; c'est normal.

**4.** Cliquez sur **Ajouter une sonde**, saisissez l’adresse d’un site, et c’est tout.

> Vous l’ouvrez depuis un autre ordinateur ? Allez sur `https://<adresse-du-serveur>:8077` et saisissez le **Jeton d’installation** du fichier `setup-token` dans le répertoire de données. Le journal dit où se trouve ce fichier.

## Vérifier les téléchargements

Chaque version publie `SHA256SUMS` à côté des archives, et le fichier de sommes lui-même est signé avec [cosign](https://docs.sigstore.dev) sans clé (l'identité du signataire est le flux de publication sur GitHub — il n'y a pas de clé privée à perdre). Pour vérifier un téléchargement :

```sh
# 1. La signature sur SHA256SUMS est authentique :
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. L'archive téléchargée correspond aux sommes signées :
sha256sum -c SHA256SUMS
```

Les versions contiennent aussi une nomenclature logicielle (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) listant les modules Go utilisés pour construire le binaire ; sa somme fait partie du `SHA256SUMS` signé.

## Une machine, deux machines, un cluster

- **Une machine :** lancez le fichier, ajoutez un moniteur, c'est fini. Ni serveur de base de données séparé, ni agents à installer.
- **Deux machines :** collez un code d'adhésion dans **Mode de fonctionnement**. Chaque machine vérifie et alerte de son côté ; si l'une tombe, les alertes continuent.
- **Un cluster :** ajoutez d’autres sites, dans la limite de nœuds de votre licence (3 nœuds gratuits, maître inclus). Chaque alerte montre ce que voit chaque site, pour distinguer « en panne partout » de « en panne d'ici ».
- **Comptes :** les comptes de connexion appartiennent à une machine et ne sont pas copiés d'une machine à l'autre. Avant qu'un standby puisse reprendre, créez-y les comptes dont vous avez besoin (**Paramètres › Utilisateurs**).

![Un moniteur en panne avec le résultat de chaque site](docs/images/screen-site-view.png)

## Pas d'avalanche d'alertes

- **Votre propre réseau est coupé ?** Un seul message sur le réseau, pas un par moniteur.
- **Un hôte est en panne ?** Ses services ne sont pas signalés un par un.
- **Limites de débit avec résumé.** Par défaut un canal envoie au plus 20 messages par minute, et une personne reçoit au plus 20 alertes par minute ; ce qui est retenu arrive en un seul résumé qui liste chaque alerte retenue. Les messages sur le système lui-même partent toujours.

## Venir d'un autre outil

Dans l'interface web, ouvrez **Configuration › Importer**, choisissez Uptime Kuma, Nagios, Checkmate ou Gatus, envoyez le fichier, vérifiez l'aperçu et ajoutez.

![Import depuis Uptime Kuma, Nagios, Checkmate ou Gatus dans l'interface web](docs/images/import.png)

Les moniteurs importés démarrent en pause : rien ne vérifie ni n’alerte avant que vous les repreniez.

Ou en ligne de commande : regardez d'abord avec `--dry-run` (rien n'est modifié), puis relancez la même commande sans.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate et Gatus : les vérifications HTTP, port, ping et DNS sont reprises, avec leurs réglages. Ce qui ne peut pas être repris est listé avec la raison, et seul ce moniteur reste dehors ; le reste s’importe, et le rapport nomme ce qui n’est pas venu.

## Mot de passe oublié ?

Sur la machine où tourne Unagikuma :

```sh
./unagikuma reset-password admin
```

Tapez le nouveau mot de passe deux fois (il ne s'affiche pas). Ajoutez `--generate` pour en obtenir un au hasard.


## Alertes, contacts et adresse d'écoute

- E-mail/SMS réservés aux contacts actifs. Le test de canal utilise la même liste.
- Une notification en échec est retentée quelques fois (`notify.channel-retries=0` pour désactiver). Les essais de sonde sont séparés.
- Une nouvelle installation sert l'UI en HTTPS auto-signé (souvent `:8077`) ; une existante garde son réglage. `--http` verrouille le HTTP en clair, `--tls-cert`/`--tls-key` votre certificat. Les agents utilisent déjà du TLS épinglé sur le même port.

## En savoir plus

- [Manuel d’utilisation (en anglais)](docs/manual.md) — tout le reste, étape par étape
- [Journal des modifications](CHANGELOG.md)

## Licence

Unagikuma Source-Available License 1.0, voir [LICENSE](LICENSE). L'utilisation en production est gratuite dans les limites gratuites (5 comptes administrateur ; 500 sondes pour une installation seule, en cluster 500 partagées plus 50 propres à chaque site ; 3 nœuds en cluster), sans les contourner et sans l'offrir comme service à des tiers ; au-delà, une licence commerciale est nécessaire. Elle ne devient jamais open source : il n'y a pas de date de changement. L'offrir à des tiers comme produit hébergé, géré, embarqué, OEM ou en marque blanche exige un accord écrit. Les versions jusqu'à v2.6.37 ont été publiées sous Apache License 2.0 et celles de v2.7.0 à v3.1.5 sous Business Source License 1.1 ; elles restent sous la licence avec laquelle elles ont été publiées.
