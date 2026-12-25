# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Monitoramento auto-hospedado em um único arquivo.** Rode em uma máquina. Adicione mais máquinas depois e vira um cluster. O mesmo programa, nada para migrar.

O nome é u(ptime) + nagi(os) + kuma (Uptime Kuma). É para quem cuida dos próprios sites e servidores e quer saber na hora quando algo cai, sem uma enxurrada de alertas.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · **Português** · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Demonstração online (só leitura, dados de exemplo)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Rodar o Unagikuma, abrir o navegador, ver a lista de monitores](docs/images/tour-v3939.gif)

![A lista de monitores de um cluster com cinco sites: o que cada um vê](docs/images/screen-monitors.png)

![A visão geral: primeiro os problemas, depois todos os monitores e o que precisa de atenção](docs/images/screen-overview.png)

## Por que o Unagikuma

- **Baixe, execute e abra o navegador.** Sem instalador e sem conta em um serviço na nuvem.
- **Um único arquivo, nada mais para instalar.** Funciona em Linux, macOS, Windows e FreeBSD. Não precisa de Node.js nem Docker, nem de um servidor de banco de dados separado (o armazenamento é embutido); no Windows, `unagikuma service install` o executa como serviço.
- **Vários lugares, uma só visão.** Adicione máquinas e elas formam um cluster: uma configuração compartilhada, e cada site verifica por conta própria e mostra o que os outros veem.
- **Alterações com rede de segurança.** Cada alteração de configuração é uma versão. Compare-a com a atual e restaure qualquer versão anterior; a restauração é, ela própria, uma nova versão.
- **Toda alteração fica registrada.** O registro de auditoria mostra quem mudou o quê, antes e depois, e sua cadeia de hashes revela se uma entrada foi alterada. Para lê-lo é preciso registro.
- **35 tipos de monitor.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, verificações por script, Docker, gRPC, Redis, PostgreSQL, MySQL, vencimento de domínio e verificações de serviço para SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP e RADIUS. Um monitor também pode vigiar um serviço do sistema, manter um estado posto à mão ou combinar outros monitores.
- **HTTPS sem proxy reverso.** Configurações › HTTPS serve o console por TLS na mesma porta: certificado autoassinado (um ano, renovação automática) ou seu PEM, grátis; certificados automáticos Let's Encrypt após o registro. HTTP pode redirecionar para HTTPS. Uma instalação nova começa com o certificado autoassinado (baixe-o lá para confiar nele nos seus dispositivos); uma existente mantém a configuração, e `--http` bloqueia o HTTP simples.
- **127 formas de enviar um alerta.** E-mail, SMS e chamadas de voz; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; e qualquer webhook. Cada canal pode ter seu próprio modelo de mensagem.
- **Vê o TLS negociado.** Cada verificação HTTPS ou TLS mostra a versão, a suíte de cifra, a troca de chaves e a assinatura do certificado combinadas, marca ajustes fracos e anota uma troca de chaves pós-quântica quando negociada. Nada para ativar.
- **Páginas de status** para manter seus usuários informados.
- **Fácil de migrar.** Traga seus monitores do Uptime Kuma, Nagios, Checkmate ou Gatus, pela página web ou pela linha de comando.
- **Também vigia números.** Tráfego de portas de switch e temperaturas por SNMP (v3 incluído), qualquer valor em uma resposta JSON, os números de aplicações conhecidas (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO e mais, ou qualquer página Prometheus /metrics descoberta automaticamente), um campo do Redis INFO ou um número que uma consulta SQL devolve, com limites e alertas de mudança brusca.
- **Asserções, não só no ar ou fora.** Respostas HTTP, TCP/UDP brutas e SNMP aceitam até seis asserções de conteúdo (corpo, caminhos JSON, hex, padrões) unidas em tudo-ou-qualquer, criadas como linhas no editor; limites de valor também aceitam faixas e igualdade.
- **Fácil de fazer backup.** Baixe só a configuração ou tudo em um arquivo cifrado, e restaure da mesma página.
- **Grátis, apoiado por patrocínio.** A vigilância e os alertas funcionam sem registro: 5 contas de administrador, 500 monitores em uma instalação única (em um cluster 500 compartilhados mais 50 na configuração própria de cada site), 3 nós em um cluster (o mestre incluído) e seu próprio nome, logo e rodapé da página de status. Peça ao autor um código de registro para desbloquear mais monitores, contas e nós, papéis de conta, o registro de auditoria, certificados ACME automáticos e manter os dezesseis temas de cor e os estilos extra. Uma licença eleva os limites que indica e nunca dá menos.
- **Temas e estilos.** Dezenove temas de cor, cada um claro e escuro: Classic Indigo, Engineering Blue e Forest Green são grátis (como a paleta Matcha predefinida e Campo); os outros dezesseis e os três outros estilos só podem ser experimentados nesta guia do navegador (nada é salvo) e são mantidos após o registro. O administrador escolhe os padrões da instalação e cada conta pode usar os seus. As cores de estado mantêm o significado.
- **Fala a sua língua.** A interface está disponível em 16 idiomas.

## Primeiros passos

**1.** Baixe o arquivo para o seu sistema em [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) e descompacte.

**2.** Execute:

```sh
./unagikuma
```

No Windows, execute `unagikuma.exe`.

No macOS o binário ainda não é notarizado; se o arquivo foi baixado com um navegador, a primeira abertura é bloqueada: execute uma vez `xattr -d com.apple.quarantine ./unagikuma`, ou tente abri-lo e depois clique em *Abrir Mesmo Assim* em Ajustes do Sistema › Privacidade e Segurança (até o macOS 14, clicar com o botão direito no Finder e escolher *Abrir* também funciona). Um arquivo baixado com `curl` ou `wget` não recebe essa marca e abre direto.

**3.** Abra https://localhost:8077 no navegador e crie sua conta de administrador. O navegador avisa uma vez sobre o certificado autoassinado; é esperado.

**4.** Clique em **Adicionar monitor**, digite o endereço de um site e pronto.

> Vai abrir de outro computador? Acesse `https://<endereço-do-servidor>:8077` e informe o **Token de instalação** do arquivo `setup-token` no diretório de dados. O registro diz onde esse arquivo está.

## Verificar downloads

Cada versão publica `SHA256SUMS` ao lado dos arquivos, e o próprio arquivo de somas é assinado com [cosign](https://docs.sigstore.dev) sem chave (a identidade de quem assina é o fluxo de publicação no GitHub — não há chave privada para perder). Para conferir um download:

```sh
# 1. A assinatura do SHA256SUMS é verdadeira:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. O arquivo baixado confere com as somas assinadas:
sha256sum -c SHA256SUMS
```

As versões também trazem uma lista de componentes de software (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) com os módulos Go usados para compilar o binário; a soma dela faz parte do `SHA256SUMS` assinado.

## Uma máquina, duas máquinas, um cluster

- **Uma máquina:** execute o arquivo, adicione um monitor e pronto. Sem servidor de banco de dados separado e sem agentes para instalar.
- **Duas máquinas:** cole um código de adesão em **Modo de operação**. Cada máquina verifica e alerta por conta própria; se uma cair, os alertas continuam.
- **Um cluster:** adicione mais sites, dentro do limite de nós da sua licença (3 nós grátis, o mestre incluído). Cada alerta mostra o que cada site vê, para distinguir "fora do ar em todo lugar" de "fora do ar daqui".
- **Contas:** as contas de login pertencem a uma máquina e não são copiadas entre máquinas. Antes de um standby poder assumir, crie nele as contas de que precisa (**Configurações › Usuários**).

![Um monitor com falha e o resultado de cada site](docs/images/screen-site-view.png)

## Sem enxurrada de alertas

- **Sua própria rede caiu?** Uma mensagem sobre a rede, não uma por monitor.
- **Um host caiu?** Os serviços dele não são avisados um a um.
- **Limites de ritmo com resumo.** Por padrão um canal envia no máximo 20 mensagens por minuto, e uma pessoa recebe no máximo 20 alertas por minuto; o que fica retido chega em um único resumo que lista cada alerta retido. Mensagens sobre o próprio sistema sempre saem.

## Vindo de outra ferramenta

Na página web, abra **Configuração › Importar**, escolha Uptime Kuma, Nagios, Checkmate ou Gatus, envie o arquivo, confira a prévia e adicione.

![Importar do Uptime Kuma, Nagios, Checkmate ou Gatus pela página web](docs/images/import.png)

Os monitores importados começam pausados: nada verifica nem alerta até você retomá-los.

Ou pela linha de comando: veja antes com `--dry-run` (nada é alterado) e depois rode o mesmo comando sem ele.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate e Gatus: as verificações HTTP, de porta, ping e DNS são migradas, com seus ajustes. O que não puder ser migrado é listado com o motivo, e só esse monitor fica de fora; o resto importa, e o relatório nomeia o que não veio.

## Esqueceu a senha?

Na máquina onde o Unagikuma roda:

```sh
./unagikuma reset-password admin
```

Digite a nova senha duas vezes (ela não aparece). Adicione `--generate` para receber uma aleatória.


## Alertas, contatos e endereço de escuta

- E-mail/SMS só para contatos ativos. O teste do canal usa a mesma lista.
- Uma notificação falhada é repetida algumas vezes (`notify.channel-retries=0` desliga). As retentativas de sonda são separadas.
- Uma instalação nova serve a UI por HTTPS autoassinado (muitas vezes `:8077`); uma existente mantém a configuração. `--http` bloqueia o HTTP simples e `--tls-cert`/`--tls-key` o seu certificado. Os agentes já usam TLS fixado na mesma porta.

## Saiba mais

- [Manual do usuário (em inglês)](docs/manual.md) — todo o resto, passo a passo
- [Histórico de mudanças](CHANGELOG.md)

## Licença

Unagikuma Source-Available License 1.0, veja [LICENSE](LICENSE). O uso em produção é gratuito dentro dos limites gratuitos (5 contas de administrador; 500 monitores em uma instalação única, em um cluster 500 compartilhados mais 50 próprios por site; 3 nós em um cluster), sem contorná-los e sem oferecê-lo como serviço a terceiros; acima disso é necessária uma licença comercial. Nunca passa a código aberto: não há data de mudança. Oferecê-lo a terceiros como produto hospedado, gerenciado, embutido, OEM ou de marca branca exige um acordo escrito. As versões até a v2.6.37 foram publicadas sob a Apache License 2.0 e da v2.7.0 à v3.1.5 sob a Business Source License 1.1; continuam sob a licença com que foram publicadas.
