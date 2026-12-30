<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo-white.svg">
    <img src="docs/logo-black.svg" alt="Panoptikon" width="90" height="120">
  </picture>
</p>

<h1 align="center">Panoptikon</h1>

Сваке секунде мери пинг и губитак пакета, памти кад се пакети губе и где: у кући, код провајдера или даље. Од тога прави извештај за провајдера.

- **Argus** (`argus/`) је сервер у Docker-у. Мери за себе, чува мерења свих уређаја и показује их на страни.
- **Iris** (`iris/`) је програм на сваком другом рачунару (Windows или Linux). Мери и шаље Argus-у преко Tailscale-а.
- `shared/` је оно што користе оба.

## Argus

```sh
mkdir -p argus/data && cd argus
curl -LO https://raw.githubusercontent.com/crnobog69/panoptikon/main/docker-compose.yml
docker compose up -d
```

Страна је на `http://<адреса сервера>:7373`. Отвара се само из кућне мреже и преко Tailscale-а.

Све је у обичној фасцикли `data` поред `docker-compose.yml`: база `argus.db`, подешавања `config.json` и токени. Резервна копија је копија те фасцикле. Мерења, сва или само из неког периода, бришу се на страни Подешавања, Мерења; уређаји и подешавања остају. Фасцикла мора да припада кориснику из реда `user:` (подразумевано 1000).

Налог (корисничко име и лозинка) правиш на страни Подешавања, Налог. Док га нема, страну може да отвори свако у кућној мрежи. Заборављена лозинка: обриши `data/login.json` и направи нов налог. Iris се не пријављује њиме, он има свој тајни кључ од повезивања.

Кад постоји налог, са почетне стране можеш да угасиш и упалиш рачунаре:

- **Гашење** мора прво да се дозволи на самом рачунару: Iris икона поред сата или `iris power on`. Рачунар се гаси минут после наредбе и то време се може отказати. На Windows-у се програми затим затварају на силу, па несачуван рад пропада. Iris мора да ради, а сам се покреће тек кад се корисник пријави; за рад и пре тога види `iris boot` ниже.
- **Паљење** шаље Wake-on-LAN сигнал. Рачунар мора да буде каблом на истом рутеру као Argus и да има укључен Wake-on-LAN.

Ако страну отвараш преко назива који Argus не познаје (на пример преко свог домена), додај га у `ARGUS_HOSTS` у `docker-compose.yml`.

## Iris

На страни Argus-а: Подешавања, Уређаји, Додај уређај. Упиши назив и добијаш једну команду за терминал новог уређаја. Она преузме, инсталира и повеже Iris:

```sh
irm http://100.101.102.103:7373/iris/windows/20261221-1448 | iex     # Windows, у PowerShell-у
curl -fsS http://100.101.102.103:7373/iris/linux/20261221-1448 | sh  # Linux
```

Може и ручно: преузми инсталацију са исте стране, па `iris connect 20261221-1448-100.101.102.103`.

Нови уређај почиње да шаље тек кад га потврдиш на страни.

```sh
iris status               # да ли је повезан и кад је последњи пут послао
iris gamemode on|off|auto # auto: сам се укључује кад се покрене игра
iris power on|off|cancel  # сме ли Argus да угаси рачунар; откажи гашење
iris boot on|off          # ради и пре него што се неко пријави
iris update               # одмах узми нову верзију
```

`iris boot on` тражи терминал покренут као администратор (на Windows-у). Iris тада ради чим се рачунар упали, а кад се неко пријави, посао преузима икона поред сата. У Tailscale-у мора да буде укључено да ради и кад нико није пријављен (Run unattended, или `tailscale set --unattended`), иначе Iris до пријаве само мери, а шаље касније. Пре уклањања Iris-а покрени `iris boot off`.

Кад инсталацију преузмеш ручно, Windows ће на првом покретању рећи да не познаје издавача, јер програм није потписан.

## config.json

Све са стране Подешавања је у `data/config.json`. Може да се мења на страни, у едитору или да га напише AI. Argus измене види сам, без поновног покретања. Ако има грешку, страна каже у ком је реду, а Argus ради са последњим исправним подешавањима.

| Поље | Значење |
| --- | --- |
| `devices.<id>` | `name` је назив на страни, `color` је `blue`, `amber`, `violet`, `pink` или `teal`. `id` је име рачунара и не мења се. |
| `account.name` | име корисника за извештај. Потпис је слика `data/signature.png`, поставља се на страни Налог. |
| `locations.<id>` | `name`, `routers` (листа MAC адреса рутера), `town` (место потписа у извештају) и `isp`. Уређај је на локацији чији рутер види. |
| `locations.<id>.isp` | `name` и `ping`, оба могу да буду `"auto"`. `ping` је адреса провајдера која одговара на пинг. `customer_number` је твој кориснички број са рачуна тог провајдера. |
| `targets[]` | `name` и `ping` (IPv4 адреса). `"home": true` је онај са почетне стране. |
| `speedtest.schedule` | `"together"`: сви по распореду `together`. `"per_device"`: сваки по свом у `per_device.<id>`, а ко га нема, по распореду `together`. |
| распоред | `enabled`, `every_hours`, `start_at` (`"07:30"`), `skip_during_gamemode` |
| `gamemode.programs` | програми који укључују Gamemode |
| `alerts` | `gotify_url`, `cooldown_minutes` и `messages`. Токен је у датотеци `data/gotify.token`, не овде. |
| `alerts.messages.<врста>` | `enabled`, `priority` од 0 до 10. Врсте: `no_internet`, `packet_loss` (има и `above_percent`), `new_device`, `speedtest_manual` и `speedtest_scheduled` (резултат ручно покренутог и оног по распореду), `speedtest_failed`, `device_offline`. |
| `updates` | `argus_auto`, `iris_auto` |

## Ажурирање

Argus на шест сати проверава да ли на GitHub-у има нове верзије. Кад је `argus_auto` укључен, сам је преузме, провери SHA-256 и поново се покрене. Ако се нова верзија не покрене три пута, враћа претходну. Iris нову верзију добија од Argus-а, никад док траје Gamemode.

Ако је репозиторијум приватан, Argus-у треба GitHub токен са правом читања у `data/github.token`.

## Израда

Треба само Go.

```sh
go test ./...
go run ./tools/build -version v0.1.0   # све у dist/
go run ./tools/demo -data .tmp/demo    # измишљена недеља мерења
go run ./argus -data .tmp/demo -port 7374
```

Нова верзија: `git tag v0.1.0 && git push origin v0.1.0`. GitHub Actions направи програме, слику `ghcr.io/crnobog69/argus` и издање.

Слова су Golos Text и JetBrains Mono (SIL Open Font License), лиценце су поред њих.
