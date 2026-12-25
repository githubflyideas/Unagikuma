# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Monitorización autoalojada en un solo archivo.** Ejecútalo en una máquina. Añade más máquinas después y se convierte en un clúster. El mismo programa, nada que migrar.

El nombre es u(ptime) + nagi(os) + kuma (Uptime Kuma). Es para quienes gestionan sus propias webs y servidores y quieren saberlo en cuanto algo cae, sin una avalancha de alertas.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · **Español** · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Demo en línea (solo lectura, datos de ejemplo)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Ejecutar Unagikuma, abrir el navegador, ver la lista de monitores](docs/images/tour-v3939.gif)

![La lista de monitores de un clúster de cinco sitios: lo que ve cada uno](docs/images/screen-monitors.png)

![La vista general: primero los problemas, luego todos los monitores y lo que necesita atención](docs/images/screen-overview.png)

## ¿Por qué Unagikuma?

- **Descarga, ejecuta y abre el navegador.** Sin instalador y sin cuenta en un servicio en la nube.
- **Un solo archivo, nada más que instalar.** Funciona en Linux, macOS, Windows y FreeBSD. No hace falta Node.js ni Docker, ni un servidor de base de datos aparte (el almacenamiento está integrado); en Windows, `unagikuma service install` lo instala como servicio.
- **Varios lugares, una sola vista.** Añade máquinas y forman un clúster: una configuración compartida, y cada sitio comprueba por su cuenta y muestra lo que ven los demás.
- **Cambios con red de seguridad.** Cada cambio de configuración es una versión. Puedes compararla con la actual y restaurar cualquier versión anterior; la restauración es a su vez una versión nueva.
- **Cada cambio queda registrado.** El registro de auditoría muestra quién cambió qué, antes y después, y su cadena de hashes revela si una entrada fue alterada. Leerlo requiere registro.
- **35 tipos de monitor.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, comprobaciones con script, Docker, gRPC, Redis, PostgreSQL, MySQL, caducidad de dominios y comprobaciones de servicio para SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP y RADIUS. Un monitor también puede vigilar un servicio del sistema, mantener un estado puesto a mano o combinar otros monitores.
- **HTTPS sin proxy inverso.** Ajustes › HTTPS sirve la consola por TLS en el mismo puerto: certificado autofirmado (un año, renovación automática) o tu PEM, gratis; certificados automáticos de Let's Encrypt al registrarte. HTTP puede redirigir a HTTPS. Una instalación nueva empieza con el certificado autofirmado (descárgalo allí para confiar en él en tus dispositivos); una existente conserva su ajuste, y `--http` bloquea el HTTP sin cifrar.
- **127 formas de enviar una alerta.** Correo, SMS y llamadas de voz; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; y cualquier webhook. Cada canal puede tener su propia plantilla de mensaje.
- **Ve el TLS que negocia.** Cada comprobación HTTPS o TLS muestra la versión, la suite de cifrado, el intercambio de claves y la firma del certificado acordados, marca los ajustes débiles y anota un intercambio de claves poscuántico cuando se negocia. Nada que activar.
- **Páginas de estado** para mantener informados a tus usuarios.
- **Fácil de cambiar.** Trae tus monitores desde Uptime Kuma, Nagios, Checkmate o Gatus, en la página web o en la línea de comandos.
- **También vigila números.** Tráfico de puertos de switch y temperaturas por SNMP (v3 incluido), cualquier valor en una respuesta JSON, los números de aplicaciones conocidas (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO y más, o cualquier página Prometheus /metrics descubierta automáticamente), un campo de Redis INFO o un número que devuelva una consulta SQL, con límites y alertas por cambio brusco.
- **Aserciones, no solo activo o caído.** Las respuestas HTTP, TCP/UDP crudas y SNMP aceptan hasta seis aserciones de contenido (cuerpo, rutas JSON, hex, patrones) unidas en todo-o-cualquiera, creadas como filas en el editor; los límites de valor también aceptan rangos e igualdad.
- **Fácil de respaldar.** Descarga solo la configuración o todo en un archivo cifrado, y restáuralo desde la misma página.
- **Gratis, con apoyo de patrocinio.** La vigilancia y las alertas funcionan sin registro: 5 cuentas de administrador, 500 monitores en una instalación única (en un clúster 500 compartidos más 50 en la configuración propia de cada sitio), 3 nodos en un clúster (el maestro incluido) y tu propio nombre, logo y pie de página de estado. Pide al autor un código de registro para desbloquear más monitores, cuentas y nodos, los roles de cuenta, el registro de auditoría, los certificados ACME automáticos y conservar los dieciséis temas de color y los estilos extra. Una licencia eleva los límites que indica y nunca da menos.
- **Temas y estilos.** Diecinueve temas de color, cada uno claro y oscuro: Classic Indigo, Engineering Blue y Forest Green son gratis (como la paleta Matcha predeterminada y Campo); los otros dieciséis y los tres estilos restantes solo se pueden probar en esta pestaña del navegador (no se guarda nada) y se conservan al registrarse. El administrador elige los valores predeterminados de la instalación y cada cuenta puede usar los suyos. Los colores de estado conservan su significado.
- **Habla tu idioma.** La interfaz está disponible en 16 idiomas.

## Primeros pasos

**1.** Descarga el archivo para tu sistema desde [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) y descomprímelo.

**2.** Ejecútalo:

```sh
./unagikuma
```

En Windows, ejecuta `unagikuma.exe`.

En macOS el binario aún no está notarizado; si descargaste el archivo con un navegador, el primer arranque se bloquea: ejecuta una vez `xattr -d com.apple.quarantine ./unagikuma`, o intenta arrancarlo y luego pulsa *Abrir igualmente* en Ajustes del Sistema › Privacidad y seguridad (hasta macOS 14 también sirve hacer clic derecho en Finder y elegir *Abrir*). Un archivo descargado con `curl` o `wget` no lleva esa marca y arranca directamente.

**3.** Abre https://localhost:8077 en el navegador y crea tu cuenta de administrador. El navegador avisa una vez sobre el certificado autofirmado; es normal.

**4.** Haz clic en **Añadir monitor**, escribe la dirección de una web y listo.

> ¿Lo abres desde otro ordenador? Entra en `https://<dirección-del-servidor>:8077` e introduce el **Token de configuración** del archivo `setup-token` en el directorio de datos. El registro dice dónde está ese archivo.

## Verificar descargas

Cada versión publica `SHA256SUMS` junto a los archivos, y el propio archivo de sumas está firmado con [cosign](https://docs.sigstore.dev) sin claves (la identidad del firmante es el flujo de publicación en GitHub; no hay clave privada que perder). Para comprobar una descarga:

```sh
# 1. La firma de SHA256SUMS es auténtica:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. El archivo descargado coincide con las sumas firmadas:
sha256sum -c SHA256SUMS
```

Las versiones también incluyen una lista de componentes de software (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) con los módulos de Go usados para compilar el binario; su suma forma parte de `SHA256SUMS` firmado.

## Una máquina, dos máquinas, un clúster

- **Una máquina:** ejecuta el archivo, añade un monitor y listo. Sin servidor de base de datos aparte ni agentes que instalar.
- **Dos máquinas:** pega un código de unión en **Modo de funcionamiento**. Cada máquina comprueba y alerta por su cuenta; si una cae, las alertas siguen llegando.
- **Un clúster:** añade más sitios, dentro del límite de nodos de tu licencia (3 nodos gratis, el maestro incluido). Cada alerta muestra lo que ve cada sitio, para distinguir «caído en todas partes» de «caído desde aquí».
- **Cuentas:** las cuentas de acceso pertenecen a una máquina y no se copian entre máquinas. Antes de que un standby pueda tomar el control, cree en él las cuentas que necesite (**Ajustes › Usuarios**).

![Un monitor caído con el resultado de cada sitio](docs/images/screen-site-view.png)

## Sin avalanchas de alertas

- **¿Se cayó tu propia red?** Un mensaje sobre la red, no uno por monitor.
- **¿Se cayó un host?** Sus servicios no se avisan uno por uno.
- **Límites de ritmo con resumen.** Por defecto un canal envía como mucho 20 mensajes por minuto, y a una persona se le envían como mucho 20 alertas por minuto; lo retenido llega en un solo resumen que lista cada alerta retenida. Los mensajes sobre el propio sistema siempre salen.

## Cambiar desde otra herramienta

En la página web abre **Configuración › Importar**, elige Uptime Kuma, Nagios, Checkmate o Gatus, sube el archivo, revisa la vista previa y añádelo.

![Importar desde Uptime Kuma, Nagios, Checkmate o Gatus en la página web](docs/images/import.png)

Los monitores importados empiezan en pausa: nada comprueba ni alerta hasta que los reanudas.

O en la línea de comandos: mira primero con `--dry-run` (no se cambia nada) y luego ejecuta el mismo comando sin él.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate y Gatus: se traen las comprobaciones HTTP, de puerto, ping y DNS, con sus ajustes. Lo que no se puede traer se muestra con el motivo, y solo ese monitor queda fuera; el resto se importa, y el informe nombra lo que no vino.

## ¿Olvidaste tu contraseña?

En la máquina donde se ejecuta Unagikuma:

```sh
./unagikuma reset-password admin
```

Escribe la nueva contraseña dos veces (no se muestra). Añade `--generate` para obtener una aleatoria.


## Alertas, contactos y dirección de escucha

- Correo/SMS solo a contactos activos. La prueba del canal usa la misma lista.
- Una notificación fallida se reintenta unas veces (`notify.channel-retries=0` lo desactiva). Los reintentos de sondeo son aparte.
- Una instalación nueva sirve la UI por HTTPS autofirmado (a menudo `:8077`); una existente conserva su ajuste. `--http` bloquea el HTTP sin cifrar y `--tls-cert`/`--tls-key` tu certificado. Los agentes ya usan TLS anclado en el mismo puerto.

## Más información

- [Manual de usuario (en inglés)](docs/manual.md) — todo lo demás, paso a paso
- [Registro de cambios](CHANGELOG.md)

## Licencia

Unagikuma Source-Available License 1.0, consulta [LICENSE](LICENSE). El uso en producción es gratuito dentro de los límites gratuitos (5 cuentas de administrador; 500 monitores en una instalación única, en un clúster 500 compartidos más 50 propios por sitio; 3 nodos en un clúster), sin eludirlos y sin ofrecerlo como servicio a terceros; por encima hace falta una licencia comercial. Nunca pasa a código abierto: no hay fecha de cambio. Ofrecerlo a terceros como producto alojado, gestionado, integrado, OEM o de marca blanca requiere un acuerdo escrito. Las versiones hasta la v2.6.37 se publicaron con la Apache License 2.0 y de la v2.7.0 a la v3.1.5 con la Business Source License 1.1; siguen bajo la licencia con la que se publicaron.
