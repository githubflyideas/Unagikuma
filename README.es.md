# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Otra herramienta más para comprobar la disponibilidad: u(ptime) + nagi(os) + kuma(Uptime Kuma).**

**Lo mejor de ambos mundos:** un archivo en una máquina funciona al momento; cuando quieras más, une otras máquinas y se convierte en un clúster. El mismo programa, nada que migrar.

Monitorización autoalojada y sencilla: entérate en cuanto tus webs o servidores caen, sin ruido.

[English](README.md) · [中文](README.zh.md) · [हिन्दी](README.hi.md) · **Español** · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md)

**▶ [Demo en línea (solo lectura, datos de ejemplo)](https://githubflyideas.github.io/Unagikuma/)**

![La lista de monitores de un clúster de cinco sitios: lo que ve cada uno](docs/images/screen-monitors.png)

## ¿Por qué Unagikuma?

- **Listo en unos 30 segundos.** Descarga un archivo, ejecútalo y abre el navegador.
- **Un solo archivo, nada más que instalar.** Funciona en Linux, macOS, Windows y FreeBSD. No hace falta Node.js, Docker ni base de datos; en Windows, `unagikuma service install` lo instala como servicio.
- **Varios lugares, una sola vista.** Añade máquinas y forman un clúster: una configuración compartida, y cada sitio comprueba por su cuenta y muestra lo que ven los demás.
- **Cambios con red de seguridad.** Cada cambio de configuración es una versión. Puedes compararla con la actual y restaurar cualquier versión anterior; la restauración es a su vez una versión nueva.
- **Cada cambio queda registrado.** El registro de auditoría muestra quién cambió qué, antes y después, y su cadena de hashes revela si una entrada fue alterada. Leerlo requiere registro.
- **Vigila lo importante.** Sitios web, servidores, puertos, ping, DNS, certificados SSL y caducidad de dominios.
- **Alertas donde ya estás.** Correo, Telegram, Slack, Discord, Feishu, DingTalk, WeCom, webhooks y más.
- **Páginas de estado** para mantener informados a tus usuarios.
- **Fácil de cambiar.** Trae tus monitores desde Uptime Kuma, Nagios, Checkmate o Gatus, en la página web o en la línea de comandos.
- **Habla tu idioma.** La interfaz está disponible en 15 idiomas.

## Primeros pasos

**1.** Descarga el archivo para tu sistema desde [Releases](https://github.com/githubflyideas/Unagikuma/releases/latest) y descomprímelo.

**2.** Ejecútalo:

```sh
./unagikuma
```

En Windows, ejecuta `unagikuma.exe`.

**3.** Abre http://localhost:8077 en el navegador y crea tu cuenta de administrador.

**4.** Haz clic en **Añadir monitor**, escribe la dirección de una web y listo.

> ¿Lo abres desde otro ordenador? Entra en `http://<dirección-del-servidor>:8077` e introduce el **Token de configuración** que mostró el programa al arrancar por primera vez.

## Una máquina, dos máquinas, un clúster

- **Una máquina:** ejecuta el archivo, añade un monitor y listo. Sin base de datos ni agentes.
- **Dos máquinas:** pega un código de unión en **Modo de funcionamiento**. Cada máquina comprueba y alerta por su cuenta; si una cae, las alertas siguen llegando.
- **Un clúster:** añade tantos sitios como quieras. Cada alerta muestra lo que ve cada sitio, para distinguir «caído en todas partes» de «caído desde aquí».
- **Cuentas:** las cuentas de acceso pertenecen a una máquina y no se copian entre máquinas. Antes de que un standby pueda tomar el control, cree en él las cuentas que necesite (**Ajustes › Usuarios**).

![Un monitor caído con el resultado de cada sitio](docs/images/screen-site-view.png)

## Sin avalanchas de alertas

- **¿Se cayó tu propia red?** Un mensaje sobre la red, no uno por monitor.
- **¿Se cayó un host?** Sus servicios no se avisan uno por uno.
- **Como mucho tres alertas por minuto y canal;** el resto llega en un solo resumen. Las recuperaciones salen siempre al instante.

## Cambiar desde otra herramienta

En la página web abre **Configuración › Importar**, elige Uptime Kuma, Nagios, Checkmate o Gatus, sube el archivo, revisa la vista previa y añádelo.

![Importar desde Uptime Kuma, Nagios, Checkmate o Gatus en la página web](docs/images/import.png)

O en la línea de comandos: mira primero con `--dry-run` (no se cambia nada) y luego ejecuta el mismo comando sin él.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate y Gatus: se traen las comprobaciones HTTP. Lo que no se puede traer exactamente se muestra y detiene la importación, así nada queda a medias.

## ¿Olvidaste tu contraseña?

En la máquina donde se ejecuta Unagikuma:

```sh
./unagikuma reset-password admin
```

Escribe la nueva contraseña dos veces (no se muestra). Añade `--generate` para obtener una aleatoria.


## Alertas, contactos y dirección de escucha

- Correo/SMS solo a contactos activos. La prueba del canal usa la misma lista.
- Una notificación fallida se reintenta unas veces (`notify.channel-retries=0` lo desactiva). Los reintentos de sondeo son aparte.
- La UI usa HTTP en claro por defecto. Prefiera un proxy inverso TLS o `--tls-cert`/`--tls-key`. Los agentes ya usan TLS anclado en el mismo puerto.

## Más información

- [Manual de usuario (en inglés)](docs/manual.md) — todo lo demás, paso a paso
- [Registro de cambios](CHANGELOG.md)

## Licencia

Unagikuma Source-Available License 1.0, consulta [LICENSE](LICENSE). El uso en producción es gratuito dentro de los límites gratuitos (5 cuentas; 300 monitores en una instalación única, en un clúster 300 compartidos más 30 propios por sitio; 3 nodos en un clúster), sin eludirlos y sin ofrecerlo como servicio a terceros; por encima hace falta una licencia comercial. Nunca pasa a código abierto: no hay fecha de cambio. Ofrecerlo a terceros como producto alojado, gestionado, integrado, OEM o de marca blanca requiere un acuerdo escrito. Las versiones hasta la v2.6.37 se publicaron con la Apache License 2.0 y de la v2.7.0 a la v3.1.5 con la Business Source License 1.1; siguen bajo la licencia con la que se publicaron.
