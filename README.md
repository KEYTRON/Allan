# Allan

Allan — автономный CLI-агент на Go: терминальный интерфейс, ReAct-loop, тулзы (bash/PTY/SSH/файлы/web), память на SQLite, семантическая память на ChromaDB и **Skill Engine**, который сам извлекает паттерны решения и переиспользует их в следующих сессиях.

Бэкенды LLM: **Anthropic**, **OpenAI**, **Ollama**, **llama.cpp server**, **LM Studio**.

> Никакого Python в рантайме. Бинарь — один файл.

---

## Скриншоты

Главный экран с tool-вызовами и автосохранением навыка:

![Главный экран Allan](agent/assets/screenshot-main.svg)

PTY-режим — sudo внутри агента, переключение фокуса по `Tab`:

![PTY с переключением фокуса](agent/assets/screenshot-pty.svg)

Skill Engine — навыки сохраняются автоматически и применяются повторно:

![Skill Engine](agent/assets/screenshot-skills.svg)

---

## Быстрый старт

```bash
cd agent
make build
./bin/allan
```

Allan при запуске сам пробует подключиться к локальным бэкендам (Ollama → llama.cpp → LM Studio) и использует первый доступный. Если ни один не запущен — покажет `[warn]` и подскажет как настроить.

### С Anthropic

```bash
export ANTHROPIC_API_KEY=sk-ant-...
./bin/allan --backend anthropic --model claude-sonnet-4-6
```

### С Ollama

```bash
ollama serve &
ollama pull llama3.2
./bin/allan --backend ollama --model llama3.2
```

---

## Возможности

### TUI

- Bubbletea + Lipgloss, без своих заливок фона — работает на фоне терминала
- Компактная шапка (версия, провайдер/модель) и карточка приветствия с моделью, папкой, ключами и подсказками
- Ответы агента рендерятся как Markdown (glamour): код, списки, заголовки — и печатаются по мере генерации, а не целиком в конце; размышления модели идут живым хвостом
- Вызовы инструментов — одна строка `⏺ bash(ls -la) ✓` и первые строки вывода; `Ctrl+O` сворачивает/разворачивает блоки, `Ctrl+E` — конкретный блок
- Поле ввода в рамке растёт вместе с текстом, над ним — подсказки slash-команд (`Tab` вставить, `↑`/`↓` выбор)
- Пока агент работает, ввод не блокируется. `Enter` — уточнение: если сейчас идёт инструмент, модель увидит его сразу после инструмента, иначе сообщение встаёт в очередь (плашка над вводом, `↑` на пустом вводе возвращает его для правки, `/queue` показывает и чистит). `Alt+Enter` или `/now <текст>` перебивает текущий запрос, `Esc` останавливает; недописанный ответ остаётся на экране и в истории, модель знает, что её прервали
- После ответа ввод освобождается сразу, даже если агент в фоне ещё сохраняет навык; следующее сообщение просто прерывает эту служебную работу
- Спиннер и таймер, пока агент думает (строка говорит, что именно происходит: думает, размышляет, отвечает, выполняет инструменты); статус-строка: модель, число вызовов, токены
- Прокрутка `PgUp`/`PgDn` и колесом мыши (лента не прыгает вниз, пока читаете историю), выделение текста — `Shift`+мышь
- `/model` и `/backend` открывают список: `↑`/`↓`, поиск набором текста, `Enter` — выбрать, `Esc` — отмена
- Информационные команды (`/help`, `/usage`, `/tools`, `/config`, `/queue`…) открывают прокручиваемое окно и не засоряют чат
- Ошибки провайдеров показываются одной понятной строкой (сообщение шлюза и подсказка), без сырого JSON
- `Ctrl+C` очищает ввод, дважды — выход
- Если локальной модели из конфига нет, Allan сам выбирает установленную (сначала `:cloud`-модели Ollama)
- Итог сессии при выходе, `allan --help` на русском

### API-ключи

Ключи хранятся в системном keyring (Secret Service — KWallet / GNOME Keyring на Linux, Keychain на macOS, Credential Manager на Windows), в `~/.allan/config.toml` попадают только тип и `base_url`. Если keyring недоступен (сервер без D-Bus, SSH), ключи уходят в `~/.allan/secrets.json` с правами `0600`; принудительно — `ALLAN_SECRETS=file`. Ключи из старых конфигов переносятся в хранилище автоматически при запуске.

```sh
allan key set openrouter            # скрытый ввод ключа, не попадает в историю shell и TUI
allan key set myllm https://host/v1 # свой OpenAI-совместимый эндпоинт
allan key list
allan key rm openrouter
```

Провайдеры из коробки: `keytron` (KEYTRON Prime: модели сайта и ваши BYOK-ключи; после `allan connect` появляется сам — сайт принимает токен воркера как ключ, иначе ключ `kp-…` из профиля; расход и баланс видны на сайте), `openrouter`, `opencode` (OpenCode Zen), `gigachat` (Сбер: хранится «ключ авторизации», временный токен Allan получает и продлевает сам, сертификат Минцифры встроен и применяется только к GigaChat), `ollama-cloud`, `huggingface`/`hf`, `featherless`, `zai`, `zai-coding`, `nvidia` (build.nvidia.com, бесплатно с лимитом), `mistral`, `gemini`, `perplexity` (модель указывается вручную: `/model perplexity/sonar`), `liquid`, `xai`/`grok`, `deepseek`, `groq`, `anthropic`, `openai`; локальные без ключа — `ollama`, `llamacpp`, `lmstudio`.

### Slash-команды

| Команда | Описание |
|---|---|
| `/help` | Список команд |
| `/model [номер\|provider/model\|name]` | Показать доступные модели или переключить модель |
| `/web [<запрос>\|on\|off\|engine <имя>\|limit <1..20>]` | Веб-поиск: без аргументов — панель (вкл/выкл, движок); `/web <запрос>` ищет в интернете и отвечает по результатам |
| `/usage` | Расход за сессию, контекст и готовность `/compact`, балансы KEYTRON Prime |
| `/compact` | Сжать историю в сводку (карточка с метриками «до → после») |
| `/resume [id]` | Продолжить сохранённую сессию (без аргументов — список) |
| `/queue [clear]` | Очередь сообщений |
| `/inspect` | Развернуть конкретный блок рассуждений, инструмента или сводки (или `Ctrl+E`; `Ctrl+O` — все сразу) |
| `/lang [ru\|en\|de]` | Язык интерфейса (без аргументов — выбор) |
| `/api add <provider> <api_key> [base_url]` | Сохранить API-ключ провайдера и включить его модели в `/model`. Облачные: `openrouter`, `ollama-cloud` (Ollama по ключу, локальный — `ollama`), `huggingface`/`hf`, `featherless` (id модели вручную: `/model featherless/<owner>/<model>`), `xai`/`grok`, `deepseek`, `groq` |
| `/api key <provider> <api_key>` | Заменить ключ провайдера |
| `/api endpoint <name> <base_url> [openai\|anthropic]` | Свой эндпоинт: другой base_url или сервер без ключа (например Ollama на другой машине) |
| `/api list` / `/api refresh` | Показать провайдеры и наличие ключей / заново опросить модели |
| `/backend [name]` | Сменить бэкенд (требует перезапуска) |
| `/tools` | Список доступных тулз |
| `/mcp` | Панель MCP-серверов: группы по состоянию, включить/выключить, переподключить, режим загрузки, инструменты, удаление; `/mcp list` — текстом |
| `/think [off\|low\|medium\|high\|max\|default\|show]` | Уровень размышлений модели (запоминается для каждой модели), `show` — последние рассуждения целиком |
| `/voice [on\|off\|stt\|tts\|lang\|record\|stop]` | Голос: панель под вводом, диктовка (зажать Пробел или Ctrl+G), озвучка ответов, язык речи (`/voice lang ru\|en\|de\|auto\|system`) |
| `/memory` | Состояние памяти |
| `/plan` | Текущий scratchpad агента |
| `/skills` | Список навыков |
| `/skills show <id>` | Показать детали навыка |
| `/skills delete <id>` | Удалить навык |
| `/skills export` | Экспорт всех навыков в JSON |
| `/clear` | Очистить историю |
| `/config` | Показать текущий конфиг |
| `/quit` | Выход |

### Тулзы

- `bash` — выполнение shell-команд (с проверкой деструктивных паттернов и таймаутом)
- `read_file` — чтение файла с line-numbers (50KB лимит без диапазона)
- `write_file` — запись в режимах `create` / `overwrite` / `append`
- `web_search` — веб-поиск через шлюз KEYTRON Prime (`POST /api/ai/v1/search`: свой SearXNG, Brave, Yggdrasil); появляется сам, когда есть ключ `keytron`; движок по умолчанию — бесплатный `searxng`, платный Brave модель может выбрать только если вы сделали его движком по умолчанию. `/web <запрос>` ищет заранее и отдаёт результаты модели, даже когда автоматический поиск выключен
- `fast_apply` — быстрые правки через Morph (только при ключе `morph` и `[tools.morph] fast_apply = true`)
- `ssh` — выполнение команд на удалённом хосте через `golang.org/x/crypto/ssh` (только key-auth, поддержка `~/.ssh/known_hosts`)
- инструменты MCP-серверов — `mcp__<сервер>__<инструмент>` (см. ниже)

### MCP-серверы

Allan подключает внешние MCP-серверы (stdio, streamable HTTP, старый SSE), и их инструменты получает агент.

```bash
allan mcp import claude            # забрать серверы из ~/.claude.json (выключенными)
allan mcp enable webclaw           # включить нужные
allan mcp add fs npx -y @modelcontextprotocol/server-filesystem ~/work
allan mcp add docs https://example.com/mcp
allan mcp list                     # состояние, инструменты, вес в токенах
allan mcp load webclaw deferred    # когда модель видит его инструменты
```

Настройки — в `~/.allan/config.toml`, секция `[mcp.<имя>]`: `command`, `args`, `env`, `url`, `transport`, `headers` (`${VAR}` раскрывается), `tools` (разрешённые), `disabled`, `timeout`, `load`.

Схемы инструментов занимают контекст в каждом запросе, поэтому они грузятся по необходимости. При `load = "auto"` (по умолчанию) схемы показываются сразу, пока все такие серверы вместе легче `[tools] mcp_auto_tokens` (4000). Если тяжелее, модель видит только каталог (строка на сервер) и сама подгружает нужное инструментом `load_tools`. Подгруженное остаётся до `/clear`. `always` — всегда сразу, `deferred` — только по требованию.

### Голос

Голосовая панель под полем ввода: спектр, выбранные движки, подсказки. Зажать Пробел — говорить (и в пустом поле, и чтобы дописать к тексту), Ctrl+G — запись с автостопом по паузе. Распознавание и озвучка идут через BYOK на KEYTRON Prime (`/api/ai/v1/audio/*`), свои ПК (воркеры Allan, удалённый Ollama с ASR-моделями) или локальные движки. В авторежиме Allan перебирает модели, пока одна не сработает, и запоминает её. Язык речи берётся из локали системы, не из языка интерфейса. Попытки пишутся в `~/.allan/voice.log`, без текста речи. В Termux голосовой ввод недоступен (нет доступа к микрофону), озвучка ответов работает.

### PTY

Для интерактивных команд (`sudo`, `vim`, `htop`, `ssh first connect`) Allan запускает PTY-сессию через `aymanbagabas/go-pty`, детектит "ожидание ввода" по тишине и паттернам (`password`, `[Y/n]`, `(yes/no)` и др.) и предлагает переключить фокус по `Tab`. Для fullscreen-программ (vim/htop) Allan уходит в `ExitAltScreen` и возвращается, когда программа завершилась.

### Scratchpad-компрессия

Агент ведёт внутренний сжатый блок состояния:

```
[SCRATCHPAD]
prev: read_file
plan: 1)read 2)patch 3)test
state: step=2 done=[read,patch] errors=[]
[/SCRATCHPAD]
```

Старые tool-results из истории сжимаются до краткой записи, оставляя в полном виде только последние N (по умолчанию 2). Это резко уменьшает контекст на больших циклах.

### Skill Engine

После цикла ≥ 3 tool calls или ≥ 10 секунд Allan просит модель извлечь паттерн в JSON, сохраняет его в SQLite (таблица `skills`) и индексирует в ChromaDB (если доступен). На следующих запросах в системный промпт добавляется блок:

```
Похожие задачи решались так:
[Навык: Анализ Go проекта] — read go.mod → ls внутренних пакетов → go vet ./...
```

Если ChromaDB не запущен — fallback на keyword-поиск через SQLite FTS5.

### Память

- SQLite (`modernc.org/sqlite`, без CGO): таблицы `sessions`, `conversations`, `skills`, `facts` (+ `facts_fts`)
- При `--resume` подгружает последние 20 сообщений предыдущей сессии
- ChromaDB (HTTP API v2): три коллекции `allan_skills`, `allan_memory`, `allan_documents`

---

## Конфигурация

Файл `~/.allan/config.toml` создаётся автоматически при первом запуске:

```toml
[agent]
workspace = "."
max_tool_calls = 50
tool_timeout = 30
scratchpad_enabled = true
scratchpad_keep_last_results = 2
skill_min_tool_calls = 3
skill_similarity_threshold = 0.75

[backend]
type = "ollama"          # anthropic | openai | ollama | llamacpp | lmstudio
model = "llama3.2"
base_url = ""            # пусто = дефолт для типа
api_key = ""

[tui]
theme = "dark"
show_timestamps = false

[memory]
enabled = true
db_path = "~/.allan/memory.db"
chromadb_url = "http://localhost:8000"
chromadb_collection_prefix = "allan"
memory_summarize_every = 20

[tools.shell]
default = "bash"
pty_enabled = true
pty_focus_key = "tab"
pty_auto_focus_on_input = true

[tools.ssh]
enabled = true
known_hosts_strict = true
default_timeout = 30

[tools.morph]              # опционально: спецмодели MorphLLM, нужен ключ allan key set morph
# fast_apply = true        # инструмент fast_apply (morph-v3-fast)
# compact = true           # /compact через morph-compactor, при ошибке — обычной моделью

[tools.web]                # веб-поиск через KEYTRON Prime (инструмент web_search и /web)
# disabled = true          # выключить автоматический поиск; /web <запрос> остаётся
engine = "searxng"         # searxng (свой сервер, бесплатно) | brave | both | ygg | all | auto
limit = 5                  # результатов на поиск (1..20)
```

## CLI флаги

```
allan [flags]

Flags:
  --backend string    Override backend from config
  --model string      Override model from config
  --workspace string  Set working directory (default: current dir)
  --resume [id]       Resume the last session, or a specific one by id
  --lang ru|en|de     Interface language
  --version           Show version
  --no-memory         Disable memory for this session

Subcommands:
  allan key set|list|rm    Provider API keys (hidden input, system keyring)
  allan connect [code]     Pair this machine with KEYTRON Prime
  allan serve              HTTP worker for the phone app and the site
```

---

## Языки интерфейса

Русский — исходный язык, английский и немецкий живут в каталоге
`internal/i18n/catalog.go` (генерируется `internal/i18n/gen.py`).

```bash
allan --lang en            # один запуск
allan --lang de help       # справка на нужном языке
```

Внутри TUI: `/lang` переключает язык на лету и запоминает его в `tui.lang`
конфига. Тест `TestEveryUserFacingStringIsTranslated` не даст добавить строку
без перевода.

---

## Allan как воркер: `allan serve` и `allan connect`

Агент умеет работать без терминала: HTTP-воркер отдаёт его телефону и сайту.
Сами тулзы, ключи и память остаются на этой машине. Наружу воркер держит
только одно исходящее соединение — туннель к сайту, входящих портов в
интернет он не открывает.

### Привязка к KEYTRON Prime

```bash
allan connect
```

Команда печатает ссылку на страницу привязки. После входа на сайт страница
выдаёт одноразовый код; Allan обменивает его на общий токен и кладёт его в
системный keyring. То же самое делает `/connect` внутри TUI, а `/connect <код>`
принимает код, минуя подсказки.

```bash
allan connect status   # что подключено
allan connect url      # только ссылка
allan connect reset    # забыть сервер и стереть токен
```

### Запуск воркера

```bash
allan serve                                  # уходит в фон: localhost:8790 + туннель к сайту
allan serve status                           # работает ли, последние строки лога
allan serve logs                             # лог: ~/.allan/serve.log
allan serve stop                             # остановить фоновый воркер
allan serve --foreground                     # в этом терминале, Ctrl+C — стоп
allan serve --listen 100.118.140.15:8790     # ещё и прямой адрес в Tailscale
allan serve --no-tunnel                      # без сайта, только локальный адрес
```

С 0.4.2 `allan serve`, запущенный из терминала, сам уходит в фон (pid в
`~/.allan/serve.pid`) и возвращает терминал. Из systemd, OpenRC, launchd и runit
терминала нет, поэтому там воркер остаётся на переднем плане, как они и ждут;
примеры в `deploy/` на всякий случай передают `--foreground` явно.

С 0.4.1 воркер сам подключается к сайту по WebSocket
(`wss://allan.keytron-prime.org/ws/allan/worker/`, адрес берётся из
`allan connect`, переопределяется `--server`) и держит это соединение,
переподключаясь при обрывах. Сайт передаёт по нему запросы к воркеру, поэтому
телефон и сайт достают ПК за любым роутером — без белого адреса, проброса
портов и Tailscale. Запросы внутри туннеля проходят ту же проверку токена,
что и прямые HTTP-запросы. Если есть и туннель, и адрес в Tailscale, сайт
идёт через туннель.

Токен берётся из keyring (то есть из `allan connect`), из `--token` или из
`ALLAN_WORKER_TOKEN`. Пустой токен — воркер не стартует: агент умеет выполнять
команды от вашего имени, и открытый без токена процесс опасен.

Воркер — обычный процесс в foreground, поэтому запускается где угодно: systemd
там не единственная система инициализации.

```bash
# systemd (user-сервис, без root)
systemctl --user enable --now allan-serve

# OpenRC: Gentoo, Void, Alpine — файл из deploy/, ставится от root,
# но сам процесс работает от пользователя (иначе агент получил бы root)
sudo cp deploy/allan-serve.openrc /etc/init.d/allan-serve
sudo chmod +x /etc/init.d/allan-serve
sudo rc-update add allan-serve default && sudo rc-service allan-serve start

# runit (Void Linux, K1OS)
sudo cp deploy/allan-serve.run /etc/sv/allan-serve/run
sudo chmod +x /etc/sv/allan-serve/run
sudo sv up allan-serve

# launchd (macOS)
cp deploy/allan-serve.plist ~/Library/LaunchAgents/ && launchctl load ~/Library/LaunchAgents/allan-serve.plist

# без init-системы вовсе: ярлык в автозагрузке рабочего стола
cp deploy/allan-serve.desktop ~/.config/autostart/
```

Все файлы — в [`deploy/`](deploy/). Токен всегда из системного keyring, поэтому
процесс нельзя запустить «просто так»: без `allan connect` воркер не стартует.

### Голос для сайта

`allan serve` сам находит, чем эта машина умеет распознавать и синтезировать речь,
и сайт показывает это в настройках голоса чата:

- `whisper` в `PATH` → `whisper-small` и модели, уже скачанные в `~/.cache/whisper`;
- модели с `asr` в имени в локальном Ollama (например `frozenlab/qwen3-asr:1.7b`): аудио
  режется ffmpeg на куски по 55 с, язык фиксируется префиллом ответа;
- `mlx_audio.tts.generate` и скачанные модели `mlx-community/*TTS*` (Qwen3-TTS CustomVoice —
  с голосами Ryan, Vivian и др.).
- на macOS — встроенный `say` (голоса из системы, в том числе русская Milena) и диктовка
  Apple на самом устройстве через помощник `~/.allan/helpers/AllanSpeech.app`;
- `whisper-ctranslate2` (faster-whisper) и `piper` с голосами в `~/.allan/voices/piper`.

Поставить недостающее без root: `allan audio setup` (диктовка macOS — нужен `swiftc`
из Xcode Command Line Tools и один раз нажать «Разрешить» в системном окне; faster-whisper
и Piper ставятся через `uv` или `pipx`, голоса Piper — с rhasspy/piper-voices).
`allan audio` показывает, что машина умеет сейчас.

Свои движки — командами в `config.toml` (`{input}`, `{outdir}`, `{lang}`, `{lang_name}`,
`{text}`, `{voice}`; пустые `{lang}`/`{voice}` выкидываются вместе с флагом перед ними):

```toml
[[audio]]
  name = "faster-whisper"
  kind = "stt"
  command = ["whisper-ctranslate2", "{input}", "--model", "small", "--language", "{lang}", "--output_dir", "{outdir}", "--output_format", "txt"]
```

Одновременно идёт одна задача речи: ноутбук с двумя загруженными моделями уходит в своп.
Для mp3 и нарезки нужен `ffmpeg`.

### HTTP API воркера

Все запросы, кроме `/health`, требуют `Authorization: Bearer <токен>`.
`X-Allan-Client` — идентификатор пользователя: сессии именуются `<client>|<session>`,
поэтому один клиент не видит и не отменяет чужой диалог даже при ошибке на сайте.

| Метод и путь | Что делает |
|---|---|
| `GET /health` | проверка живости, без токена |
| `GET /v1/state` | модель, рабочая папка, тулзы, провайдеры, сессии |
| `POST /v1/chat` | `{"session","text"}` → SSE-поток событий агента |
| `POST /v1/stop` | прервать текущий ход |
| `GET /v1/history` | последние сообщения сессии (переживает перезапуск) |
| `POST /v1/session/new\|clear\|delete` | управление сессиями |
| `GET /v1/models?provider=` | каталог моделей провайдера |
| `POST /v1/model` | `{"provider","model"}` — смена модели, как `/model` в TUI |
| `GET /v1/skills` | навыки Skill Engine |
| `GET /v1/llm` | модели этой машины для сайта: локальные провайдеры (Ollama, llama.cpp, LM Studio) и свои OpenAI-совместимые адреса |
| `* /v1/llm/<провайдер>/…` | прокси к OpenAI API этого провайдера с ключом с этой машины (публичные облака и сам сайт не проксируются); кавычки, в которые модель заворачивает `<file>`-блоки, снимаются на лету |
| `GET /v1/audio` | движки речи этой машины: распознавание (`stt`) и синтез (`tts`) с голосами |
| `POST /v1/audio/transcriptions` | `{"model","language","input_audio":{"data","format"}}` → `{"text"}` (формат JSON-API OpenRouter) |
| `POST /v1/audio/speech` | `{"model","input","voice","language","response_format"}` → байты аудио |

События SSE: `start`, `tool_call`, `tool_result`, `final`, `warn`,
`skill_saved`, `done` — в каждом `session`, у `tool_call` ещё `tool`, `tool_id`, `args`.

```bash
curl -N -H "Authorization: Bearer $TOKEN" -H "X-Allan-Client: me" \
  -d '{"session":"s1","text":"что в ~/git?"}' http://127.0.0.1:8790/v1/chat
```

### Схема с сайтом

```
телефон  ──HTTPS──▶  allan.keytron-prime.org  (nginx → Django)
                          проверка пользователя, SSE-прокси
                                ▲ WebSocket-туннель (исходящий от ПК)
                                │   или Tailscale на адрес воркера
                        allan serve на ПК
```

- Страница привязки: `https://allan.keytron-prime.org/pair/` (вход по сессии сайта).
- Обмен кода на токен: `POST /api/allan/pair/exchange/`.
- Вход телефона: `POST /api/allan/auth/token/` (логин, пароль, опционально код 2FA) → токен.
- Остальное проксируется как есть: `/api/allan/chat/` (SSE), `/state/`, `/stop/`,
  `/history/`, `/session/`, `/models/`, `/model/`, `/skills/`.
- Настройки на сервере: `ALLAN_WORKER_URL`, `ALLAN_ENABLED=0` — аварийный выключатель.
- Доступ получают все зарегистрированные пользователи сайта; токены воркера хранятся
  в Django, показываются замаскированными.

**Грабля nginx:** если в `location` есть хотя бы один `proxy_set_header`, то все
заголовки уровня `server` НЕ наследуются — включая `Host`. Без `Host $host` Django
получает `127.0.0.1:8001` и отвечает `DisallowedHost` (400). Заголовки нужно
дублировать в каждом `location`.

---

## Сессии: `--resume` и `/resume`

```bash
allan --resume                        # последняя завершённая сессия
allan --resume 2fee4aad-f783-…        # конкретная сессия
```

История грузится в контекст модели **и** на экран, а сессия переоткрывается под
тем же id — продолжение дописывается в ту же переписку. Внутри TUI то же самое
делает `/resume` (`/resume` без аргументов показывает список последних сессий).

Если ход прервался — например, локальная модель зависла и вы перешли на
облачную, — Allan повторяет ваш же запрос на новой модели сам, а не просит
перепечатать его. Вручную это `/retry`.

---

## Архитектура

```
agent/
├── cmd/allan/                 # точка входа
├── config/                    # TOML конфиг
└── internal/
    ├── tui/                   # bubbletea + lipgloss
    ├── agent/                 # ReAct-loop, scratchpad
    ├── backend/               # anthropic, openai-like (ollama/openai/llamacpp/lmstudio)
    ├── tools/                 # bash, read_file, write_file, search, ssh
    ├── pty/                   # PTY-обёртка, детект ожидания ввода
    ├── memory/                # SQLite (sessions, conversations, skills, facts)
    ├── skills/                # Skill Engine: извлечение и переиспользование
    └── vector/                # ChromaDB v2 HTTP клиент + NoopStore
```

ReAct-цикл:

```
user_input → planner → [tool_call → tool_result] × N → final_response
```

Лимиты: 50 tool calls и 30 сек на тулзу (конфигурируемо).

---

## Сборка и тесты

```bash
cd agent
make build      # → bin/allan
make test       # go test ./...
make vet        # go vet ./...
make install    # go install ./cmd/allan
```

Сборка чистая на `go 1.24`+, без CGO. Бинарь ~17 МБ.

---

## Лицензия

См. `LICENSE`.
