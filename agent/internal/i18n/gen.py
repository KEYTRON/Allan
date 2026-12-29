#!/usr/bin/env python3
"""Generates internal/i18n/catalog.go from the Russian source strings found in
the TUI and the CLI. A string missing from TRANSLATIONS is reported, not
silently skipped, so a new Russian message cannot reach users untranslated."""
import re
import glob
import sys
from collections import OrderedDict

EN = {}
DE = {}


def add(ru, en, de):
    EN[ru] = en
    DE[ru] = de


# --- machine identity (allan id, connect) ---
add("  id машины %s\n", "  machine id %s\n", "  Maschinen-ID %s\n")
add("  адрес     %s (по нему сайт достучится до воркера)\n",
    "  address   %s (the site reaches the worker here)\n",
    "  Adresse   %s (hierüber erreicht die Seite den Worker)\n")
add("  адрес     не найден (нет Tailscale): укажите --address http://<ip>:8790",
    "  address   not found (no Tailscale): pass --address http://<ip>:8790",
    "  Adresse   nicht gefunden (kein Tailscale): --address http://<ip>:8790 angeben")
add("Эта машина", "This machine", "Diese Maschine")
add("  имя        %s\n", "  name       %s\n", "  Name       %s\n")
add("  id         %s\n", "  id         %s\n", "  ID         %s\n")
add("  система    %s\n", "  system     %s\n", "  System     %s\n")
add("  адрес      %s (Tailscale)\n", "  address    %s (Tailscale)\n", "  Adresse    %s (Tailscale)\n")
add("  адрес      Tailscale не найден", "  address    Tailscale not found", "  Adresse    Tailscale nicht gefunden")
add("  привязка   нет — allan connect", "  pairing    none — allan connect", "  Kopplung   keine — allan connect")
add("  привязка   %s как «%s»\n", "  pairing    %s as “%s”\n", "  Kopplung   %s als „%s“\n")
add("id хранится в %s и не меняется при обновлении и повторной привязке.",
    "The id is kept in %s and does not change on upgrade or re-pairing.",
    "Die ID liegt in %s und ändert sich weder beim Update noch bei erneuter Kopplung.")
add("\nЭта машина: %s · id %s  (подробнее: allan id)\n",
    "\nThis machine: %s · id %s  (details: allan id)\n",
    "\nDiese Maschine: %s · ID %s  (Details: allan id)\n")

# --- slash commands and help ---
add("Список команд", "List of commands", "Befehlsliste")
add("Выбрать модель из списка (↑↓, поиск, Enter) или /model <provider/model>",
    "Pick a model from the list (arrows, search, Enter) or /model <provider/model>",
    "Modell aus der Liste wählen (Pfeiltasten, Suche, Enter) oder /model <anbieter/modell>")
add("API-ключи и эндпоинты: /api add|key|endpoint|list|use|remove|refresh",
    "API keys and endpoints: /api add|key|endpoint|list|use|remove|refresh",
    "API-Schlüssel und Endpunkte: /api add|key|endpoint|list|use|remove|refresh")
add("Выбрать провайдера, затем его модель", "Pick a provider, then its model",
    "Anbieter wählen, dann dessen Modell")
add("Продолжить сессию: /resume <id> (без аргументов — список последних)",
    "Resume a session: /resume <id> (no arguments lists recent ones)",
    "Sitzung fortsetzen: /resume <id> (ohne Argument werden die letzten gelistet)")
add("Связать машину с KEYTRON Prime: /connect <код> (страница выдаёт код)",
    "Pair this machine with KEYTRON Prime: /connect <code> (the page issues a code)",
    "Diese Maschine mit KEYTRON Prime verbinden: /connect <Code> (die Seite gibt einen Code aus)")
add("Список доступных тулз", "List of available tools", "Liste der verfügbaren Werkzeuge")
add("Состояние памяти", "Memory state", "Speicherzustand")
add("Текущий план агента (scratchpad)", "Current agent plan (scratchpad)",
    "Aktueller Agentenplan (Scratchpad)")
add("Список навыков (или show/delete/export)", "List of skills (or show/delete/export)",
    "Liste der Fähigkeiten (oder show/delete/export)")
add("Сжать историю в сводку, чтобы экономить контекст и токены",
    "Compress the history into a summary to save context and tokens",
    "Verlauf zu einer Zusammenfassung verdichten, um Kontext und Tokens zu sparen")
add("Очистить историю", "Clear the history", "Verlauf leeren")
add("Показать текущий конфиг", "Show the current config", "Aktuelle Konfiguration anzeigen")
add("Выход", "Quit", "Beenden")
add("Команды\n", "Commands\n", "Befehle\n")
add("\nКлавиши\n", "\nKeys\n", "\nTasten\n")
add("отправить; в подсказке — выполнить выбранную команду",
    "send; with the popup open — run the highlighted command",
    "senden; bei offener Vorschlagsliste — gewählten Befehl ausführen")
add("дополнить команду; при запущенном shell — переключить фокус",
    "complete a command; with a running shell — switch focus",
    "Befehl vervollständigen; bei laufender Shell — Fokus wechseln")
add("выбор в подсказке или списке, иначе история ввода",
    "move in the popup or list, otherwise walk the input history",
    "in Vorschlagsliste oder Liste bewegen, sonst Eingabehistorie durchgehen")
add("закрыть подсказку или список; пока агент работает — остановить его, написанное остаётся",
    "close the suggestion or list; while the agent works — stop it, what was written stays",
    "Vorschlag oder Liste schließen; während der Agent arbeitet — ihn anhalten, Geschriebenes bleibt")
add("прокрутка, колесо мыши тоже работает", "scroll; the mouse wheel works too",
    "scrollen; auch das Mausrad funktioniert")
add("Shift+мышь", "Shift+mouse", "Shift+Maus")
add("выделить и скопировать текст", "select and copy text", "Text markieren und kopieren")
add("очистить ввод; дважды на пустом вводе — выход",
    "clear the input; twice on an empty input — quit",
    "Eingabe leeren; zweimal bei leerer Eingabe — beenden")
add("\nВне TUI: allan key set <provider>, allan connect, allan serve. Справка: allan --help",
    "\nOutside the TUI: allan key set <provider>, allan connect, allan serve. Help: allan --help",
    "\nAußerhalb der TUI: allan key set <anbieter>, allan connect, allan serve. Hilfe: allan --help")

# --- picker, rendering ---
add("Enter — выбрать, печатайте для поиска", "Enter — choose, type to search",
    "Enter — auswählen, tippen zum Suchen")
add("  ничего не найдено", "  nothing found", "  nichts gefunden")
add("%d/%d · ↑↓ выбор · Enter выбрать · Esc отмена · печатайте для поиска",
    "%d/%d · ↑↓ move · Enter choose · Esc cancel · type to search",
    "%d/%d · ↑↓ wählen · Enter übernehmen · Esc abbrechen · tippen zum Suchen")
add("(нет вывода)", "(no output)", "(keine Ausgabe)")
add("    … ещё %d строк", "    … %d more lines", "    … noch %d Zeilen")

# --- session, thinking, skills ---
add("/ — команды, или просто напишите задачу",
    "/ — commands, or just write your task",
    "/ — Befehle, oder schreiben Sie einfach Ihre Aufgabe")
add("История сжата. Модель дальше видит эту сводку:",
    "History compressed. The model now sees this summary:",
    "Verlauf verdichtet. Das Modell sieht ab jetzt diese Zusammenfassung:")
add("Нажмите Ctrl+C ещё раз, чтобы выйти", "Press Ctrl+C again to quit",
    "Nochmal Ctrl+C drücken, um zu beenden")
add("Остановлено", "Stopped", "Angehalten")
add("добавить API-ключ", "add an API key", "API-Schlüssel hinzufügen")
add("заменить ключ провайдера", "replace a provider key", "Anbieterschlüssel ersetzen")
add("свой эндпоинт (base_url)", "custom endpoint (base_url)", "eigener Endpunkt (base_url)")
add("показать сохранённые провайдеры", "show saved providers", "gespeicherte Anbieter anzeigen")
add("опросить модели всех провайдеров", "query the models of all providers",
    "Modelle aller Anbieter abfragen")
add("сделать провайдера активным", "make a provider active", "Anbieter aktivieren")
add("удалить провайдера", "remove a provider", "Anbieter entfernen")
add("сначала обновить список моделей", "refresh the model list first",
    "zuerst die Modellliste aktualisieren")
add("выбрать модель", "choose a model", "Modell wählen")
add("Повторяю последний запрос на %s/%s%s", "Repeating the last request on %s/%s%s",
    "Letzte Anfrage wird auf %s/%s wiederholt%s")
add("Allan думает", "Allan is thinking", "Allan denkt nach")
add("\nЭта облачная модель платная на вашем тарифе Ollama — выберите другую: /model",
    "\nThis cloud model costs money on your Ollama plan — pick another one: /model",
    "\nDieses Cloud-Modell ist in Ihrem Ollama-Tarif kostenpflichtig — wählen Sie ein anderes: /model")
add("Навык сохранён: %q (/skills чтобы посмотреть)",
    "Skill saved: %q (/skills to look at it)",
    "Fähigkeit gespeichert: %q (/skills zeigt sie an)")
add("(scratchpad пуст)", "(scratchpad is empty)", "(Scratchpad ist leer)")
add("Память отключена", "Memory is disabled", "Speicher ist deaktiviert")
add("Память включена\nsession=%s\ndb=%s\nchromadb=%s\ntool_calls=%d\ntokens_in=%d\ntokens_out=%d",
    "Memory is on\nsession=%s\ndb=%s\nchromadb=%s\ntool_calls=%d\ntokens_in=%d\ntokens_out=%d",
    "Speicher ist an\nsession=%s\ndb=%s\nchromadb=%s\ntool_calls=%d\ntokens_in=%d\ntokens_out=%d")
add("Смена бэкенда требует перезапуска. Установлено в конфиге: ",
    "Switching the backend needs a restart. Set in the config: ",
    "Ein Backend-Wechsel braucht einen Neustart. In der Konfiguration gesetzt: ")
add("Неизвестная команда: ", "Unknown command: ", "Unbekannter Befehl: ")
add("Память отключена, продолжать нечего", "Memory is disabled, nothing to resume",
    "Speicher ist deaktiviert, nichts fortzusetzen")
add("Нет завершённых сессий", "No finished sessions", "Keine abgeschlossenen Sitzungen")
add("Последние сессии (/resume <id>):\n", "Recent sessions (/resume <id>):\n",
    "Letzte Sitzungen (/resume <id>):\n")
add("  %d. %s  %s/%s  сообщений: %d\n", "  %d. %s  %s/%s  messages: %d\n",
    "  %d. %s  %s/%s  Nachrichten: %d\n")
add("Сессия не найдена или пуста: ", "Session not found or empty: ",
    "Sitzung nicht gefunden oder leer: ")
add("Сессия загружена, но не переоткрыта: ", "Session loaded but not reopened: ",
    "Sitzung geladen, aber nicht wieder geöffnet: ")

# --- connect ---
add("\n\nВоркер для телефона и сайта запускается отдельно: allan serve",
    "\n\nThe worker for the phone and the site runs separately: allan serve",
    "\n\nDer Worker für Handy und Webseite läuft getrennt: allan serve")
add("Связь с KEYTRON Prime удалена, токен стёрт.",
    "Pairing with KEYTRON Prime removed, token deleted.",
    "Verbindung zu KEYTRON Prime gelöscht, Token entfernt.")
add("Код не принят: ", "Code rejected: ", "Code abgelehnt: ")
add("Машина связана с ", "Machine paired with ", "Maschine verbunden mit ")
add("\nтокен ", "\ntoken ", "\nToken ")
add(" в системном keyring\nзапустите воркер: allan serve",
    " in the system keyring\nstart the worker: allan serve",
    " im System-Keyring\nWorker starten: allan serve")
add("Skills engine не инициализирован", "Skill Engine is not initialised",
    "Skill-Engine ist nicht initialisiert")
add("Навыков пока нет.", "No skills yet.", "Noch keine Fähigkeiten.")
add("Навык удалён.", "Skill deleted.", "Fähigkeit gelöscht.")
add("Подкоманды: show, delete, export", "Subcommands: show, delete, export",
    "Unterbefehle: show, delete, export")

# --- /api ---
add("/api list — провайдеры, эндпоинты и где лежат ключи",
    "/api list — providers, endpoints and where the keys live",
    "/api list — Anbieter, Endpunkte und wo die Schlüssel liegen")
add("/api add <provider> <api_key> [base_url] — ключ провайдера (и свой base_url)",
    "/api add <provider> <api_key> [base_url] — provider key (and a custom base_url)",
    "/api add <anbieter> <api_key> [base_url] — Anbieterschlüssel (und eigener base_url)")
add("/api key <provider> <api_key> — заменить только ключ",
    "/api key <provider> <api_key> — replace only the key",
    "/api key <anbieter> <api_key> — nur den Schlüssel ersetzen")
add("/api endpoint <name> <base_url> [openai|anthropic] — свой эндпоинт без ключа или смена base_url",
    "/api endpoint <name> <base_url> [openai|anthropic] — custom endpoint without a key, or change base_url",
    "/api endpoint <name> <base_url> [openai|anthropic] — eigener Endpunkt ohne Schlüssel oder base_url wechseln")
add("/api remove <provider> — удалить провайдер вместе с ключом",
    "/api remove <provider> — remove the provider together with its key",
    "/api remove <anbieter> — Anbieter samt Schlüssel entfernen")
add("Ключ безопаснее вводить вне TUI: allan key set <provider> (скрытый ввод).",
    "Safer to enter a key outside the TUI: allan key set <provider> (hidden input).",
    "Schlüssel sicherer außerhalb der TUI eingeben: allan key set <anbieter> (verdeckte Eingabe).")
add("Ключи хранятся в ", "Keys are stored in ", "Schlüssel liegen in ")
add(", не в config.toml.", ", not in config.toml.", ", nicht in config.toml.")
add("Провайдеры: ", "Providers: ", "Anbieter: ")
add("; локальные: ollama, llamacpp, lmstudio.", "; local: ollama, llamacpp, lmstudio.",
    "; lokal: ollama, llamacpp, lmstudio.")
add("Ключ для %s сохранён в %s. Выполните /api refresh или /model, чтобы обновить список моделей.",
    "Key for %s saved in %s. Run /api refresh or /model to update the model list.",
    "Schlüssel für %s in %s gespeichert. Führen Sie /api refresh oder /model aus, um die Modellliste zu aktualisieren.")
add("Ключ для %s обновлён (%s).", "Key for %s updated (%s).", "Schlüssel für %s aktualisiert (%s).")
add("Тип эндпоинта: openai (OpenAI-совместимый) или anthropic",
    "Endpoint type: openai (OpenAI-compatible) or anthropic",
    "Endpunkt-Typ: openai (OpenAI-kompatibel) oder anthropic")
add("Эндпоинт %s → %s сохранён. Ключ при необходимости: /api key %s <api_key>",
    "Endpoint %s → %s saved. Key if needed: /api key %s <api_key>",
    "Endpunkt %s → %s gespeichert. Schlüssel falls nötig: /api key %s <api_key>")
add("ключ не удалён: ", "key not removed: ", "Schlüssel nicht entfernt: ")
add("Провайдер и его ключ удалены: ", "Provider and its key removed: ",
    "Anbieter und Schlüssel entfernt: ")
add("Подкоманды /api: list, add, key, endpoint, use, remove, refresh",
    "/api subcommands: list, add, key, endpoint, use, remove, refresh",
    "/api Unterbefehle: list, add, key, endpoint, use, remove, refresh")
add("пустое имя провайдера", "empty provider name", "leerer Anbietername")
add("%s не входит в список известных провайдеров — укажите base_url: /api add %s <api_key> <base_url>",
    "%s is not a known provider — give a base_url: /api add %s <api_key> <base_url>",
    "%s ist kein bekannter Anbieter — base_url angeben: /api add %s <api_key> <base_url>")
add("хранилище ключей не инициализировано", "key store is not initialised",
    "Schlüsselspeicher ist nicht initialisiert")
add("не удалось сохранить ключ в %s: %w", "could not save the key in %s: %w",
    "Schlüssel konnte nicht in %s gespeichert werden: %w")
add("не настроено", "not configured", "nicht eingerichtet")
add("Модель не найдена. Сначала выполните /model или /api refresh, затем /model <номер>.",
    "Model not found. Run /model or /api refresh first, then /model <number>.",
    "Modell nicht gefunden. Führen Sie zuerst /model oder /api refresh aus, dann /model <Nummer>.")
add("не удалось получить модели: %s", "could not fetch models: %s",
    "Modelle konnten nicht geladen werden: %s")
add("Модели не найдены. Для API-провайдера добавьте ключ: /api add <provider> <api_key>",
    "No models found. For an API provider add a key: /api add <provider> <api_key>",
    "Keine Modelle gefunden. Für einen API-Anbieter einen Schlüssel hinzufügen: /api add <anbieter> <api_key>")
add("Текущая модель: %s/%s\n\n", "Current model: %s/%s\n\n", "Aktuelles Modell: %s/%s\n\n")
add("\nВыбор: /model <номер> или /model <provider>/<model>",
    "\nChoose: /model <number> or /model <provider>/<model>",
    "\nAuswahl: /model <Nummer> oder /model <anbieter>/<modell>")
add("\nfeatherless: каталог ~20 тыс. моделей в список не выводится, выбор по id: /model featherless/<owner>/<model> (список: featherless.ai/models)",
    "\nfeatherless: the catalogue of ~20k models is not listed; choose by id: /model featherless/<owner>/<model> (list: featherless.ai/models)",
    "\nfeatherless: Der Katalog mit ~20 Tsd. Modellen wird nicht aufgelistet; Auswahl per ID: /model featherless/<owner>/<modell> (Liste: featherless.ai/models)")
add("API-провайдеры не настроены. Добавить: /api add <provider> <api_key> [base_url]\nКлючи хранятся в ",
    "No API providers configured. Add one: /api add <provider> <api_key> [base_url]\nKeys are stored in ",
    "Keine API-Anbieter eingerichtet. Hinzufügen: /api add <anbieter> <api_key> [base_url]\nSchlüssel liegen in ")
add("нет", "no", "nein")
add("есть", "yes", "ja")
add("%s%s: type=%s base_url=%s ключ=%s\n", "%s%s: type=%s base_url=%s key=%s\n",
    "%s%s: type=%s base_url=%s Schlüssel=%s\n")
add("\nКлючи хранятся в ", "\nKeys are stored in ", "\nSchlüssel liegen in ")
add("Модель сменена: %s/%s", "Model changed: %s/%s", "Modell gewechselt: %s/%s")

# --- status bar, welcome, pickers ---
add("%s… %s · %s · Esc — остановить", "%s… %s · %s · Esc — stop",
    "%s… %s · %s · Esc — anhalten")
add("Загрузка…", "Loading…", "Wird geladen…")
add("модель", "model", "Modell")
add("папка", "folder", "Ordner")
add("ключи API", "API keys", "API-Schlüssel")
add("выбрать модель: ↑↓, поиск, Enter", "pick a model: arrows, search, Enter",
    "Modell wählen: Pfeiltasten, Suche, Enter")
add("ключи провайдеров и свои эндпоинты", "provider keys and custom endpoints",
    "Anbieterschlüssel und eigene Endpunkte")
add("все команды", "all commands", "alle Befehle")
add("дополнить команду", "complete a command", "Befehl vervollständigen")
add("подсказки и история ввода", "suggestions and input history",
    "Vorschläge und Eingabehistorie")
add("остановить агента", "stop the agent", "Agenten stoppen")
add("выход", "quit", "beenden")
add("  %d из %d · ↑↓ выбор · Tab вставить", "  %d of %d · ↑↓ move · Tab insert",
    "  %d von %d · ↑↓ wählen · Tab einfügen")
add(" · Tab: фокус ", " · Tab: focus ", " · Tab: Fokus ")
add("инструменты %d · токены %s · /help ", "tools %d · tokens %s · /help ",
    "Werkzeuge %d · Tokens %s · /help ")
add("не для чата", "not for chat", "nicht für Chat")
add("облако Ollama", "Ollama cloud", "Ollama Cloud")
add("бесплатно", "free", "kostenlos")
add("Модели не найдены. Добавьте ключ: /api add <provider> <api_key>",
    "No models found. Add a key: /api add <provider> <api_key>",
    "Keine Modelle gefunden. Schlüssel hinzufügen: /api add <anbieter> <api_key>")
add("Выбор модели", "Model picker", "Modellauswahl")
add("локальный", "local", "lokal")
add(" · без ключа", " · no key", " · ohne Schlüssel")
add("Выбор провайдера", "Provider picker", "Anbieterauswahl")
add("Продолжена сессия %s — %d сообщений. Всё дальше дописывается в неё же.",
    "Resumed session %s — %d messages. Everything from now on is appended to it.",
    "Sitzung %s fortgesetzt — %d Nachrichten. Alles Weitere wird daran angehängt.")
add("Сжимаю историю", "Compressing the history", "Verlauf wird verdichtet")
add(" токенов", " tokens", " Tokens")

# --- CLI: connect ---
add("Запустите: allan connect", "Run: allan connect", "Ausführen: allan connect")
add("Запустить воркер:  allan serve", "Start the worker:  allan serve",
    "Worker starten:  allan serve")
add("не удалось сбросить: %v\n", "could not reset: %v\n", "Zurücksetzen fehlgeschlagen: %v\n")
add("Связь с %s удалена, токен воркера стёрт.\n",
    "Pairing with %s removed, worker token deleted.\n",
    "Verbindung zu %s gelöscht, Worker-Token entfernt.\n")
add("Нечего сбрасывать.", "Nothing to reset.", "Nichts zum Zurücksetzen.")
add("Код со страницы: ", "Code from the page: ", "Code von der Seite: ")
add("ввод кода: %v\n", "reading the code: %v\n", "Code-Eingabe: %v\n")
add("пустой код, ничего не подключено", "empty code, nothing was paired",
    "leerer Code, es wurde nichts verbunden")
add("не получилось обменять код: %v\n", "could not exchange the code: %v\n",
    "Code konnte nicht eingetauscht werden: %v\n")
add("Проверьте, что код ещё действителен и вы вошли на %s\n",
    "Check that the code is still valid and that you are signed in to %s\n",
    "Prüfen Sie, ob der Code noch gültig ist und Sie bei %s angemeldet sind\n")
add("Машина связана с %s\n", "Machine paired with %s\n", "Maschine verbunden mit %s\n")
add("  имя       %s\n", "  name      %s\n", "  Name      %s\n")
add("  токен     %s (в системном keyring)\n", "  token     %s (in the system keyring)\n",
    "  Token     %s (im System-Keyring)\n")
add("Теперь запустите воркер, чтобы телефон и сайт до него достучались:",
    "Now start the worker so the phone and the site can reach it:",
    "Starten Sie jetzt den Worker, damit Handy und Webseite ihn erreichen:")

# --- CLI: key ---
add("%-14s type=%-9s base_url=%s ключ=%s\n", "%-14s type=%-9s base_url=%s key=%s\n",
    "%-14s type=%-9s base_url=%s Schlüssel=%s\n")
add("Провайдеры не настроены.", "No providers configured.", "Keine Anbieter eingerichtet.")
add("Хранилище ключей:", "Key store:", "Schlüsselspeicher:")
add("%s не входит в список известных провайдеров — укажите base_url: allan key set %s <base_url>\n",
    "%s is not a known provider — give a base_url: allan key set %s <base_url>\n",
    "%s ist kein bekannter Anbieter — base_url angeben: allan key set %s <base_url>\n")
add("API-ключ для %s: ", "API key for %s: ", "API-Schlüssel für %s: ")
add("Токен Hugging Face (hf_…, huggingface.co/settings/tokens): ",
    "Hugging Face token (hf_…, huggingface.co/settings/tokens): ",
    "Hugging-Face-Token (hf_…, huggingface.co/settings/tokens): ")
add("Ключ авторизации GigaChat (developers.sber.ru/studio → API-ключи; не Client Secret): ",
    "GigaChat authorisation key (developers.sber.ru/studio → API keys; not a Client Secret): ",
    "GigaChat-Autorisierungsschlüssel (developers.sber.ru/studio → API-Schlüssel; kein Client Secret): ")
add("ввод ключа: %v\n", "reading the key: %v\n", "Schlüssel-Eingabe: %v\n")
add("пустой ключ, ничего не сохранено", "empty key, nothing was saved",
    "leerer Schlüssel, es wurde nichts gespeichert")
add("не удалось сохранить ключ в %s: %v\n", "could not save the key in %s: %v\n",
    "Schlüssel konnte nicht in %s gespeichert werden: %v\n")
add("Ключ для %s сохранён (%s), base_url=%s\n", "Key for %s saved (%s), base_url=%s\n",
    "Schlüssel für %s gespeichert (%s), base_url=%s\n")
add("ключ не удалён: %v\n", "key not removed: %v\n", "Schlüssel nicht entfernt: %v\n")
add("Удалено:", "Removed:", "Entfernt:")

# --- CLI: main ---
add("провайдер", "provider", "Anbieter")
add("рабочая папка", "working folder", "Arbeitsordner")
add("продолжить сессию (пусто = последняя)", "resume a session (empty = the last one)",
    "Sitzung fortsetzen (leer = die letzte)")
add("версия", "version", "Version")
add("без памяти", "without memory", "ohne Speicher")
add("Создан дефолтный конфиг: %s\n", "Default config created: %s\n",
    "Standardkonfiguration erstellt: %s\n")
add("Продолжена сессия %s: сообщений %d, модель %s/%s\n",
    "Resumed session %s: %d messages, model %s/%s\n",
    "Sitzung %s fortgesetzt: %d Nachrichten, Modell %s/%s\n")
add("◆ allan · сессия завершена за %s\n", "◆ allan · session finished in %s\n",
    "◆ allan · Sitzung beendet in %s\n")
add("  модель       %s/%s\n", "  model        %s/%s\n", "  Modell       %s/%s\n")
add("  инструменты  %d (✓ %d  ✗ %d)\n", "  tools        %d (✓ %d  ✗ %d)\n",
    "  Werkzeuge    %d (✓ %d  ✗ %d)\n")
add("  токены       %d вход · %d выход\n", "  tokens       %d in · %d out\n",
    "  Token        %d Eingang · %d Ausgang\n")
add("  сессия       %s (продолжить: allan --resume %s)\n",
    "  session      %s (continue: allan --resume %s)\n",
    "  Sitzung      %s (fortsetzen: allan --resume %s)\n")

# --- CLI: serve ---
add("адрес слушания", "listen address", "Adresse zum Lauschen")
add("общий токен", "shared token", "gemeinsamer Token")
add("сколько сессий держать", "how many sessions to keep", "wie viele Sitzungen behalten")
add("слушать на всех интерфейсах", "listen on all interfaces", "auf allen Schnittstellen lauschen")
add("\nСначала свяжите машину с KEYTRON Prime: allan connect\n",
    "\nPair this machine with KEYTRON Prime first: allan connect\n",
    "\nBinden Sie die Maschine zuerst an KEYTRON Prime: allan connect\n")
add("не удалось занять %s: %v\n", "could not bind %s: %v\n", "%s konnte nicht belegt werden: %v\n")
add("◆ allan serve %s слушает %s\n", "◆ allan serve %s is listening on %s\n",
    "◆ allan serve %s lauscht auf %s\n")
add("  токен      %s (%s)\n", "  token      %s (%s)\n", "  Token      %s (%s)\n")
add("  страница   %s/pair\n", "  page       %s/pair\n", "  Seite      %s/pair\n")
add("  остановить: Ctrl+C\n\n", "  stop: Ctrl+C\n\n", "  beenden: Strg+C\n\n")
add("воркер остановлен", "worker stopped", "Worker gestoppt")
add("нет токена воркера", "no worker token", "kein Worker-Token")
add("из --token", "from --token", "aus --token")
add("из ALLAN_WORKER_TOKEN", "from ALLAN_WORKER_TOKEN", "aus ALLAN_WORKER_TOKEN")
add("из allan connect", "from allan connect", "aus allan connect")


def unescape(s):
    """Turn Go source escapes into the real characters they denote."""
    return (s.replace("\\n", "\n").replace("\\t", "\t")
             .replace('\\"', '"').replace("\\\\", "\\"))


add("Язык интерфейса: %s\n", "Interface language: %s\n", "Sprache der Oberfläche: %s\n")
add("Язык не найден: %s. Доступны: ru, en, de.", "Language not found: %s. Available: ru, en, de.",
    "Sprache nicht gefunden: %s. Verfügbar: ru, en, de.")
add("Язык интерфейса: %s", "Interface language: %s", "Sprache der Oberfläche: %s")
add("  %s — /lang %s\n", "  %s — /lang %s\n", "  %s — /lang %s\n")
add("язык интерфейса: ru, en, de", "interface language: ru, en, de", "Sprache der Oberfläche: ru, en, de")
add("модель", "model", "Modell")
add("продолжить сессию: --resume [id] (без id — последняя)",
    "resume a session: --resume [id] (without an id — the last one)",
    "Sitzung fortsetzen: --resume [id] (ohne id — die letzte)")

# --- long help texts (whole blocks are one catalog entry each) ---
add('Allan %s — автономный агент в терминале\n\nИспользование:\n  allan [флаги]                 запустить TUI в текущей папке\n  allan key set <provider>      сохранить API-ключ (скрытый ввод, системный keyring)\n  allan key list | rm <provider>\n  allan connect [код]           связать эту машину с KEYTRON Prime (страница выдаёт код)\n  allan serve                   HTTP-воркер для телефона и сайта (обычно в фоне)\n  allan audio [setup]           голос этой машины для сайта: что умеет, поставить движки\n  allan mcp                     MCP-серверы для агента: list, add, rm, import claude\n  allan id                      имя, уникальный id и адрес этой машины\n  allan help                    эта справка\n\nФлаги:\n  --model <имя>          модель на этот запуск (например glm-5.2:cloud)\n  --backend <провайдер>  провайдер на этот запуск: ollama, openrouter, opencode, ...\n  --workspace <папка>    рабочая папка агента (по умолчанию текущая)\n  --resume [id]          продолжить последнюю сессию или конкретную по id\n  --lang <ru|en|de>      язык интерфейса\n  --no-memory            не читать и не писать память\n  --version              показать версию\n\nПровайдеры:\n  облачные   %s\n  локальные  ollama, llamacpp, lmstudio (без ключа, находятся автоматически)\n\nВнутри TUI: /help — команды, /model — выбрать модель, /api — ключи и эндпоинты,\n/connect — связать машину с KEYTRON Prime, /lang — язык интерфейса.\n\nФайлы:\n  ~/.allan/config.toml   настройки (без ключей)\n  ~/.allan/memory.db     память и сессии\n  ключи                  системный keyring, иначе ~/.allan/secrets.json (0600)\n\nПримеры:\n  allan key set openrouter\n  allan connect                       # печатает ссылку и ждёт код со страницы\n  allan serve --listen 127.0.0.1:8790\n  allan --backend opencode --model deepseek-v4-flash-free\n  allan --workspace ~/git/project --resume\n',
    'Allan %s — autonomous terminal agent\n\nUsage:\n  allan [flags]                  start the TUI in the current folder\n  allan key set <provider>       store an API key (hidden input, system keyring)\n  allan key list | rm <provider>\n  allan connect [code]            pair this machine with KEYTRON Prime (the page issues a code)\n  allan serve                    HTTP worker for the phone and the site (usually in the background)\n  allan audio [setup]            the voice of this machine for the site: what it can do, install engines\n  allan mcp                      MCP servers for the agent: list, add, rm, import claude\n  allan id                       name, unique id and address of this machine\n  allan help                     this help\n\nFlags:\n  --model <name>           model for this run (for example glm-5.2:cloud)\n  --backend <provider>     provider for this run: ollama, openrouter, opencode, ...\n  --workspace <folder>     agent working folder (the current one by default)\n  --resume [id]            continue the last session, or a specific one by id\n  --lang <ru|en|de>        interface language\n  --no-memory              do not read or write memory\n  --version                show the version\n\nProviders:\n  cloud   %s\n  local   ollama, llamacpp, lmstudio (no key, found automatically)\n\nInside the TUI: /help — commands, /model — pick a model, /api — keys and endpoints,\n/connect — pair the machine with KEYTRON Prime, /lang — interface language.\n\nFiles:\n  ~/.allan/config.toml   settings (no keys)\n  ~/.allan/memory.db     memory and sessions\n  keys                   system keyring, otherwise ~/.allan/secrets.json (0600)\n\nExamples:\n  allan key set openrouter\n  allan connect                       # prints the link and waits for the code\n  allan serve --listen 127.0.0.1:8790\n  allan --backend opencode --model deepseek-v4-flash-free\n  allan --workspace ~/git/project --resume\n',
    'Allan %s — autonomer Agent im Terminal\n\nVerwendung:\n  allan [Flags]                  TUI im aktuellen Ordner starten\n  allan key set <anbieter>       API-Schlüssel speichern (verdeckte Eingabe, System-Keyring)\n  allan key list | rm <anbieter>\n  allan connect [Code]           Maschine mit KEYTRON Prime verbinden (die Seite gibt einen Code aus)\n  allan serve                    HTTP-Worker für Handy und Webseite (läuft meist im Hintergrund)\n  allan audio [setup]            Stimme dieser Maschine für die Webseite: was sie kann, Engines installieren\n  allan mcp                      MCP-Server für den Agenten: list, add, rm, import claude\n  allan id                       Name, eindeutige ID und Adresse dieser Maschine\n  allan help                     diese Hilfe\n\nFlags:\n  --model <name>           Modell für diesen Lauf (zum Beispiel glm-5.2:cloud)\n  --backend <anbieter>     Anbieter für diesen Lauf: ollama, openrouter, opencode, ...\n  --workspace <ordner>     Arbeitsordner des Agenten (standardmäßig der aktuelle)\n  --resume [id]            letzte Sitzung oder eine bestimmte per id fortsetzen\n  --lang <ru|en|de>        Sprache der Oberfläche\n  --no-memory              Speicher nicht lesen und nicht schreiben\n  --version                Version anzeigen\n\nAnbieter:\n  Cloud   %s\n  lokal   ollama, llamacpp, lmstudio (ohne Schlüssel, automatisch erkannt)\n\nIn der TUI: /help — Befehle, /model — Modell wählen, /api — Schlüssel und Endpunkte,\n/connect — Maschine mit KEYTRON Prime verbinden, /lang — Sprache der Oberfläche.\n\nDateien:\n  ~/.allan/config.toml   Einstellungen (keine Schlüssel)\n  ~/.allan/memory.db     Speicher und Sitzungen\n  Schlüssel              System-Keyring, sonst ~/.allan/secrets.json (0600)\n\nBeispiele:\n  allan key set openrouter\n  allan connect                       # gibt den Link aus und wartet auf den Code\n  allan serve --listen 127.0.0.1:8790\n  allan --backend opencode --model deepseek-v4-flash-free\n  allan --workspace ~/git/project --resume\n')
add('allan key — API-ключи провайдеров (хранятся в системном keyring, не в config.toml)\n\n  allan key set <provider> [base_url]   ввести ключ скрытым вводом (или из stdin)\n  allan key login openrouter            войти в OpenRouter, ключ выдаст он сам\n  allan key rm <provider>               удалить провайдер и его ключ\n  allan key list                        провайдеры, эндпоинты и наличие ключей\n\nИзвестные провайдеры: %s\nДля своего OpenAI-совместимого эндпоинта укажите base_url.\n',
    'allan key — provider API keys (kept in the system keyring, not in config.toml)\n\n  allan key set <provider> [base_url]   enter a key with hidden input (or from stdin)\n  allan key login openrouter            sign in to OpenRouter, it issues the key itself\n  allan key rm <provider>               remove a provider and its key\n  allan key list                        providers, endpoints and whether a key is set\n\nKnown providers: %s\nFor your own OpenAI-compatible endpoint give a base_url.\n',
    'allan key — API-Schlüssel der Anbieter (liegen im System-Keyring, nicht in config.toml)\n\n  allan key set <anbieter> [base_url]  Schlüssel mit verdeckter Eingabe eingeben (oder aus stdin)\n  allan key login openrouter           bei OpenRouter anmelden, der Schlüssel kommt von dort\n  allan key rm <anbieter>              Anbieter und Schlüssel entfernen\n  allan key list                       Anbieter, Endpunkte und vorhandene Schlüssel\n\nBekannte Anbieter: %s\nFür einen eigenen OpenAI-kompatiblen Endpunkt base_url angeben.\n')
add('allan serve — HTTP-воркер: отдаёт агента телефону и сайту\n\n  allan serve [флаги]      запустить в фоне (из терминала) и вернуть терминал\n  allan serve status       работает ли, последние строки лога\n  allan serve logs         лог воркера (~/.allan/serve.log)\n  allan serve stop         остановить фоновый воркер\n\nФлаги:\n  --listen <addr>     адрес слушания (по умолчанию 127.0.0.1:8790)\n  --token <токен>     общий секрет; иначе берётся из connect (keyring) или ALLAN_WORKER_TOKEN\n  --workspace <папка> рабочая папка агента\n  --max-sessions <n>  сколько сессий держать в памяти (по умолчанию 32)\n  --public            слушать на всех интерфейсах (осторожно: только за TLS-прокси)\n  --no-tunnel         не подключаться к сайту (только локальный адрес / Tailscale)\n  --server <url>      адрес KEYTRON Prime для туннеля (по умолчанию из allan connect)\n  --foreground        не уходить в фон (так его запускают systemd, OpenRC, launchd)\n\nТокен хранится в системном keyring. Воркер сам держит исходящее WebSocket-\nсоединение с сайтом (туннель), поэтому телефон и сайт достают его за любым\nроутером, без белого адреса и без Tailscale. Входящих портов наружу он не\nоткрывает: локальный адрес нужен только для доступа с этой машины или по\nTailscale.\n\nПримеры:\n  allan serve                                   # в фоне: localhost + туннель к сайту\n  allan serve --foreground                      # в этом терминале, Ctrl+C — стоп\n  allan serve --listen 100.118.140.15:8790      # ещё и прямой адрес в Tailscale\n  ALLAN_WORKER_TOKEN=… allan serve --listen 0.0.0.0:8790   # за обратным прокси\n',
    'allan serve — HTTP worker: serves the agent to the phone and the site\n\n  allan serve [flags]      start in the background (from a terminal) and give the terminal back\n  allan serve status       whether it runs, the last log lines\n  allan serve logs         worker log (~/.allan/serve.log)\n  allan serve stop         stop the background worker\n\nFlags:\n  --listen <addr>     listen address (127.0.0.1:8790 by default)\n  --token <token>     shared secret; otherwise taken from connect (keyring) or ALLAN_WORKER_TOKEN\n  --workspace <dir>   agent working folder\n  --max-sessions <n>  how many sessions to keep in memory (32 by default)\n  --public            listen on all interfaces (careful: only behind a TLS proxy)\n  --no-tunnel         do not connect to the site (local address / Tailscale only)\n  --server <url>      KEYTRON Prime address for the tunnel (from allan connect by default)\n  --foreground        stay in the foreground (this is how systemd, OpenRC, launchd run it)\n\nThe token is kept in the system keyring. The worker keeps an outgoing WebSocket\nconnection to the site (the tunnel), so the phone and the site reach it behind\nany router, without a public address and without Tailscale. It opens no\ninbound ports to the outside: the local address is only for this machine or\nTailscale.\n\nExamples:\n  allan serve                                   # in the background: localhost + tunnel to the site\n  allan serve --foreground                      # in this terminal, Ctrl+C stops it\n  allan serve --listen 100.118.140.15:8790      # plus a direct Tailscale address\n  ALLAN_WORKER_TOKEN=… allan serve --listen 0.0.0.0:8790   # behind a reverse proxy\n',
    'allan serve — HTTP-Worker: liefert den Agenten ans Handy und die Webseite\n\n  allan serve [Flags]      im Hintergrund starten (aus dem Terminal) und das Terminal freigeben\n  allan serve status       ob er läuft, letzte Logzeilen\n  allan serve logs         Worker-Log (~/.allan/serve.log)\n  allan serve stop         Hintergrund-Worker stoppen\n\nFlags:\n  --listen <addr>     Adresse zum Lauschen (standardmäßig 127.0.0.1:8790)\n  --token <token>     gemeinsames Geheimnis; sonst aus connect (Keyring) oder ALLAN_WORKER_TOKEN\n  --workspace <ordner> Arbeitsordner des Agenten\n  --max-sessions <n>  wie viele Sitzungen im Speicher bleiben (standardmäßig 32)\n  --public            auf allen Schnittstellen lauschen (Vorsicht: nur hinter einem TLS-Proxy)\n  --no-tunnel         nicht mit der Webseite verbinden (nur lokale Adresse / Tailscale)\n  --server <url>      Adresse von KEYTRON Prime für den Tunnel (standardmäßig aus allan connect)\n  --foreground        im Vordergrund bleiben (so starten ihn systemd, OpenRC, launchd)\n\nDer Token liegt im System-Keyring. Der Worker hält eine ausgehende WebSocket-\nVerbindung zur Webseite (den Tunnel), daher erreichen Handy und Webseite ihn\nhinter jedem Router, ohne öffentliche Adresse und ohne Tailscale. Nach außen\nöffnet er keine eingehenden Ports: die lokale Adresse ist nur für diese\nMaschine oder Tailscale.\n\nBeispiele:\n  allan serve                                   # im Hintergrund: localhost + Tunnel zur Webseite\n  allan serve --foreground                      # in diesem Terminal, Strg+C stoppt\n  allan serve --listen 100.118.140.15:8790      # zusätzlich eine direkte Tailscale-Adresse\n  ALLAN_WORKER_TOKEN=… allan serve --listen 0.0.0.0:8790   # hinter einem Reverse-Proxy\n')
add('не уходить в фон', 'stay in the foreground', 'im Vordergrund bleiben')
add('allan serve уже работает в фоне (pid %d). Остановить: allan serve stop\n', 'allan serve is already running in the background (pid %d). Stop it: allan serve stop\n', 'allan serve läuft bereits im Hintergrund (PID %d). Stoppen: allan serve stop\n')
add('не удалось запустить воркер: %v\n', 'could not start the worker: %v\n', 'Worker konnte nicht gestartet werden: %v\n')
add('воркер не запустился, подробности выше', 'the worker did not start, see above', 'der Worker ist nicht gestartet, Details oben')
add('туннель: на связи', 'tunnel: connected', 'Tunnel: verbunden')
add('\nallan serve работает в фоне (pid %d)\n  лог        %s\n  состояние  allan serve status\n  остановить allan serve stop\n', '\nallan serve is running in the background (pid %d)\n  log        %s\n  status     allan serve status\n  stop       allan serve stop\n', '\nallan serve läuft im Hintergrund (PID %d)\n  Log        %s\n  Status     allan serve status\n  Stoppen    allan serve stop\n')
add('фоновый allan serve не запущен', 'no background allan serve is running', 'kein allan serve im Hintergrund aktiv')
add('не удалось остановить pid %d: %v\n', 'could not stop pid %d: %v\n', 'PID %d konnte nicht gestoppt werden: %v\n')
add('allan serve остановлен (pid %d)\n', 'allan serve stopped (pid %d)\n', 'allan serve gestoppt (PID %d)\n')
add('фоновый allan serve не запущен. Запустить: allan serve', 'no background allan serve is running. Start it: allan serve', 'kein allan serve im Hintergrund aktiv. Starten: allan serve')
add('allan serve работает в фоне (pid %d), лог %s\n\n', 'allan serve is running in the background (pid %d), log %s\n\n', 'allan serve läuft im Hintergrund (PID %d), Log %s\n\n')
add('лог пуст: ', 'log is empty: ', 'Log ist leer: ')
add('allan audio — голос на этой машине для чата KEYTRON Prime\n\n  allan audio              что машина умеет: распознавание и озвучка\n  allan audio setup        поставить движки (без root): диктовка macOS,\n                           faster-whisper, голоса Piper\n  allan audio setup --yes  то же без вопросов\n\nСайт видит эти движки, пока запущен allan serve.\n', 'allan audio — the voice of this machine for the KEYTRON Prime chat\n\n  allan audio              what the machine can do: speech recognition and speech\n  allan audio setup        install engines (no root): macOS dictation,\n                           faster-whisper, Piper voices\n  allan audio setup --yes  the same without questions\n\nThe site sees these engines while allan serve is running.\n', 'allan audio — die Stimme dieser Maschine für den KEYTRON-Prime-Chat\n\n  allan audio              was die Maschine kann: Spracherkennung und Sprachausgabe\n  allan audio setup        Engines installieren (ohne Root): macOS-Diktat,\n                           faster-whisper, Piper-Stimmen\n  allan audio setup --yes  dasselbe ohne Rückfragen\n\nDie Webseite sieht diese Engines, solange allan serve läuft.\n')
add('Движков речи на этой машине нет. Поставить: allan audio setup', 'No speech engines on this machine. Install: allan audio setup', 'Keine Sprach-Engines auf dieser Maschine. Installieren: allan audio setup')
add('Распознавание речи', 'Speech recognition', 'Spracherkennung')
add('Озвучка', 'Speech', 'Sprachausgabe')
add('✓ диктовка macOS уже настроена', '✓ macOS dictation is already set up', '✓ macOS-Diktat ist bereits eingerichtet')
add('· диктовка macOS: нужен компилятор Swift — xcode-select --install', '· macOS dictation: the Swift compiler is needed — xcode-select --install', '· macOS-Diktat: der Swift-Compiler wird benötigt — xcode-select --install')
add('Настроить диктовку macOS (распознавание на этом Mac, бесплатно)? macOS один раз спросит разрешение.', 'Set up macOS dictation (recognition on this Mac, free)? macOS will ask for permission once.', 'macOS-Diktat einrichten (Erkennung auf diesem Mac, kostenlos)? macOS fragt einmal nach der Erlaubnis.')
add('✗ диктовка macOS: %v\n', '✗ macOS dictation: %v\n', '✗ macOS-Diktat: %v\n')
add('✓ диктовка macOS готова', '✓ macOS dictation is ready', '✓ macOS-Diktat ist bereit')
add('· озвучка macOS (say) работает без установки; русский голос Milena докачивается в Системных настройках → Универсальный доступ → Устный контент → Системный голос', '· macOS speech (say) works without installing anything; the Russian voice Milena is downloaded in System Settings → Accessibility → Spoken Content → System Voice', '· macOS-Sprachausgabe (say) funktioniert ohne Installation; die russische Stimme Milena lädt man in Systemeinstellungen → Bedienungshilfen → Gesprochene Inhalte → Systemstimme')
add('Поставить faster-whisper (распознавание, быстрее openai-whisper; модель скачается при первом запросе)?', 'Install faster-whisper (recognition, faster than openai-whisper; the model downloads on the first request)?', 'faster-whisper installieren (Erkennung, schneller als openai-whisper; das Modell wird beim ersten Aufruf geladen)?')
add('✓ faster-whisper готов', '✓ faster-whisper is ready', '✓ faster-whisper ist bereit')
add('Поставить Piper (озвучка) с русским и английским голосом, ~130 МБ?', 'Install Piper (speech) with a Russian and an English voice, ~130 MB?', 'Piper (Sprachausgabe) mit einer russischen und einer englischen Stimme installieren, ~130 MB?')
add('✓ Piper готов', '✓ Piper is ready', '✓ Piper ist bereit')
add('\nЧтобы сайт увидел новые движки, перезапустите воркер: allan serve stop && allan serve', '\nRestart the worker so the site sees the new engines: allan serve stop && allan serve', '\nStarten Sie den Worker neu, damit die Webseite die neuen Engines sieht: allan serve stop && allan serve')
add("не подключаться к сайту", "do not connect to the site", "nicht mit der Webseite verbinden")
add("адрес KEYTRON Prime", "KEYTRON Prime address", "Adresse von KEYTRON Prime")
add("на связи с сайтом", "connected to the site", "mit der Webseite verbunden")
add("нет связи с сайтом, переподключаюсь", "no connection to the site, reconnecting", "keine Verbindung zur Webseite, verbinde neu")
add("  туннель    %s\n", "  tunnel     %s\n", "  Tunnel     %s\n")
add("  туннель    %v\n", "  tunnel     %v\n", "  Tunnel     %v\n")
add("  туннель    выключен (--no-tunnel)\n", "  tunnel     off (--no-tunnel)\n", "  Tunnel     aus (--no-tunnel)\n")
add("%s  туннель: %s\n", "%s  tunnel: %s\n", "%s  Tunnel: %s\n")
add('allan connect — связать эту машину с KEYTRON Prime\n\n  allan connect              показать страницу и принять код оттуда\n  allan connect <код>        сразу обменять код на токен (для скриптов)\n  allan connect status       что сейчас подключено\n  allan connect url          только ссылка на страницу привязки\n  allan connect reset        забыть сервер и удалить токен\n\nФлаги:\n  --server <url>    адрес KEYTRON Prime (по умолчанию %s, или ALLAN_SERVER_URL)\n  --name <имя>      как подписать этот ПК в приложении (по умолчанию имя хоста)\n  --address <url>   где сайт достучится до воркера (по умолчанию Tailscale-адрес\n                    этой машины и порт 8790)\n\nКак это работает: страница выдаёт одноразовый код после входа на сайт,\nэта команда обменивает код на общий токен и кладёт его в системный keyring.\nДальше телефон и сайт обращаются к агенту через сервер с этим токеном.\n',
    'allan connect — pair this machine with KEYTRON Prime\n\n  allan connect              show the page and take the code from it\n  allan connect <code>       exchange the code for a token right away (for scripts)\n  allan connect status       what is connected right now\n  allan connect url          just the link to the pairing page\n  Allan connect reset        forget the server and delete the token\n\nFlags:\n  --server <url>    KEYTRON Prime address (%s by default, or ALLAN_SERVER_URL)\n  --name <name>     how this PC is labelled in the app (hostname by default)\n  --address <url>   where the site reaches the worker (Tailscale address of this\n                    machine and port 8790 by default)\n\nHow it works: the page issues a one-time code after you sign in, this command\nexchanges the code for a shared token and keeps it in the system keyring. The\nphone and the site then reach the agent through the server with that token.\n',
    'allan connect — diese Maschine mit KEYTRON Prime verbinden\n\n  allan connect              Seite anzeigen und den Code von dort übernehmen\n  allan connect <Code>       Code sofort gegen einen Token tauschen (für Skripte)\n  allan connect status       was gerade verbunden ist\n  allan connect url          nur den Link zur Kopplungsseite\n  allan connect reset        Server vergessen und Token löschen\n\nFlags:\n  --server <url>    Adresse von KEYTRON Prime (standardmäßig %s, oder ALLAN_SERVER_URL)\n  --name <Name>     Bezeichnung dieses PCs in der App (standardmäßig der Hostname)\n  --address <url>   unter dieser Adresse erreicht die Seite den Worker (standardmäßig\n                    die Tailscale-Adresse dieser Maschine, Port 8790)\n\nSo funktioniert es: die Seite gibt nach der Anmeldung einen einmaligen Code aus,\ndieser Befehl tauscht ihn gegen einen gemeinsamen Token und legt ihn im System-Keyring\nab. Danach erreichen Handy und Webseite den Agenten über den Server mit diesem Token.\n')

# --- model picker sections (catalog.go) ---
add("Этот ПК", "This PC", "Dieser PC")
add("Мои ПК", "My PCs", "Meine PCs")
add("BYOK", "BYOK", "BYOK")
add("Напрямую", "Direct", "Direkt")
add("наши модели", "our models", "unsere Modelle")
add(" · через KEYTRON", " · via KEYTRON", " · über KEYTRON")
add("не подключено · /connect", "not connected · /connect", "nicht verbunden · /connect")
add("токен не найден в keyring · /connect <код>", "token not found in keyring · /connect <code>", "Token nicht im Keyring · /connect <Code>")
add("$%s/$%s за 1M", "$%s/$%s per 1M", "$%s/$%s pro 1M")
add("войти в KEYTRON Prime", "sign in to KEYTRON Prime", "bei KEYTRON Prime anmelden")
add("Все", "All", "Alle")
add("только бесплатные", "free only", "nur kostenlose")
add("%d/%d · ↑↓/колесо выбор · ←→ провайдер · Tab раздел · Ctrl+F бесплатные · Enter выбрать · Esc отмена · печатайте для поиска",
    "%d/%d · ↑↓/wheel move · ←→ provider · Tab section · Ctrl+F free · Enter pick · Esc cancel · type to search",
    "%d/%d · ↑↓/Rad wählen · ←→ Anbieter · Tab Bereich · Ctrl+F kostenlos · Enter nehmen · Esc abbrechen · tippen zum Suchen")

# --- /usage (usage.go) ---
add("Расход: эта сессия, сегодня, месяц, год и балансы", "Spending: this session, today, month, year and balances", "Verbrauch: diese Sitzung, heute, Monat, Jahr und Guthaben")
add("Считаю расход…", "Counting usage…", "Verbrauch wird berechnet…")
add("Сессия · с %s (%s)\n", "Session · since %s (%s)\n", "Sitzung · seit %s (%s)\n")
add("  ходов %d · токены %s → %s · инструменты %d\n", "  turns %d · tokens %s → %s · tools %d\n", "  Züge %d · Tokens %s → %s · Werkzeuge %d\n")
add("  через KEYTRON: %s\n", "  via KEYTRON: %s\n", "  über KEYTRON: %s\n")
add("Сегодня", "Today", "Heute")
add("Этот месяц", "This month", "Dieser Monat")
add("Этот год", "This year", "Dieses Jahr")
add("\nKEYTRON Prime не ответил: %v\n", "\nKEYTRON Prime did not answer: %v\n", "\nKEYTRON Prime antwortet nicht: %v\n")
add("\nДень, месяц и год считает KEYTRON Prime, а эта машина к нему не подключена: %s\n",
    "\nDay, month and year are counted by KEYTRON Prime, and this machine is not connected to it: %s\n",
    "\nTag, Monat und Jahr zählt KEYTRON Prime, diese Maschine ist aber nicht verbunden: %s\n")
add("\nБалансы\n", "\nBalances\n", "\nGuthaben\n")
add("без ограничений", "unlimited", "unbegrenzt")
add("нет средств", "no funds", "kein Guthaben")
add(" (ключ на сайте)", " (key on the site)", " (Schlüssel auf der Seite)")
add(" (ключ Allan)", " (Allan key)", " (Allan-Schlüssel)")
add("не ответил: ", "no answer: ", "keine Antwort: ")
add("лимит ключа", "key limit", "Schlüssellimit")
add("  остаток сообщают DeepSeek, OpenRouter и ElevenLabs; у остальных — только в их кабинетах",
    "  DeepSeek, OpenRouter and ElevenLabs report what is left; others only in their dashboards",
    "  DeepSeek, OpenRouter und ElevenLabs melden das Restguthaben; andere nur in ihren Konten")
add("%s · %d запр. · %s ток.", "%s · %d req. · %s tok.", "%s · %d Anfr. · %s Tok.")
add(" · списано $%.4f", " · charged $%.4f", " · abgebucht $%.4f")

# --- folded catalog (picker.go) ---
add("  … ещё %s — ←→ провайдер, Tab раздел или поиск", "  … %s more — ←→ provider, Tab section or search", "  … noch %s — ←→ Anbieter, Tab Bereich oder suchen")
add("недавняя", "recent", "zuletzt")
add("популярная", "popular", "beliebt")

add("токены %s · /help ", "tokens %s · /help ", "Tokens %s · /help ")

# --- вход в OpenRouter (allan key login openrouter) ---
add("не удалось начать вход: %v\n", "could not start sign-in: %v\n", "Anmeldung konnte nicht gestartet werden: %v\n")
add("Войдите в OpenRouter и разрешите доступ:", "Sign in to OpenRouter and allow access:", "Bei OpenRouter anmelden und Zugriff erlauben:")
add("Жду ответа браузера. Если он открыт на другой машине, вставьте сюда адрес, на который он перешёл:",
    "Waiting for the browser. If it is open on another machine, paste the address it went to here:",
    "Warte auf den Browser. Läuft er auf einem anderen Rechner, die Adresse, zu der er wechselte, hier einfügen:")
add("После входа страница покажет код — вставьте его сюда:", "After sign-in the page shows a code — paste it here:",
    "Nach der Anmeldung zeigt die Seite einen Code — hier einfügen:")
add("время на вход вышло (10 минут)", "sign-in timed out (10 minutes)", "Zeit für die Anmeldung abgelaufen (10 Minuten)")
add("пустой код, ничего не сохранено", "empty code, nothing saved", "leerer Code, nichts gespeichert")
add("OpenRouter не выдал ключ: %v\n", "OpenRouter did not issue a key: %v\n", "OpenRouter hat keinen Schlüssel ausgegeben: %v\n")
add("Готово, вернитесь в терминал.", "Done, go back to the terminal.", "Fertig, zurück zum Terminal.")
add("API-ключ OpenRouter (пусто — войти через OpenRouter в браузере): ",
    "OpenRouter API key (empty — sign in to OpenRouter in the browser): ",
    "OpenRouter-API-Schlüssel (leer — im Browser bei OpenRouter anmelden): ")

# --- голосовой модуль: каталог BYOK / Мои ПК / Realtime (/voice stt|tts|voice|realtime) ---
add(" · живой режим включён (автоотправка + озвучка)",
    " · live mode on (auto-send + speech)",
    " · Live-Modus an (Autosenden + Sprachausgabe)")
add("Голосовой вывод (TTS) включён · ",
    "Voice output (TTS) on · ",
    "Sprachausgabe (TTS) an · ")
add(" 🎙 Зажать Пробел — говорить · Ctrl+G — запись · /voice stt|tts|realtime — выбор BYOK/ПК",
    " 🎙 Hold Space to speak · Ctrl+G to record · /voice stt|tts|realtime to pick BYOK/PC",
    " 🎙 Leertaste halten zum Sprechen · Ctrl+G Aufnahme · /voice stt|tts|realtime BYOK/PC wählen")
add("выбрать мультимодальную Realtime аудио-модель и живой режим",
    "pick a multimodal Realtime audio model and live mode",
    "multimodales Realtime-Audiomodell und Live-Modus wählen")
add("не озвучивать ответы агента",
    "do not speak agent replies",
    "Antworten des Agenten nicht vorlesen")
add("выбрать модель синтеза речи (BYOK, Мои ПК, Локально) или вкл/выкл",
    "pick a speech synthesis model (BYOK, My PCs, Local) or turn on/off",
    "Sprachsynthesemodell wählen (BYOK, Meine PCs, Lokal) oder ein/aus")
add("Модель распознавания речи (STT — BYOK, Мои ПК, Realtime, Локально)",
    "Speech recognition model (STT — BYOK, My PCs, Realtime, Local)",
    "Spracherkennungsmodell (STT — BYOK, Meine PCs, Realtime, Lokal)")
add("Использование: /voice [stt|tts|voice|lang|realtime|refresh|auto|record|test|stop|on|off]",
    "Usage: /voice [stt|tts|voice|lang|realtime|refresh|auto|record|test|stop|on|off]",
    "Verwendung: /voice [stt|tts|voice|lang|realtime|refresh|auto|record|test|stop|on|off]")
add("выбрать модель распознавания (BYOK, Мои ПК, Realtime, Локально)",
    "pick a recognition model (BYOK, My PCs, Realtime, Local)",
    "Erkennungsmodell wählen (BYOK, Meine PCs, Realtime, Lokal)")
add("Модель синтеза речи (TTS — BYOK, Мои ПК, Локально)",
    "Speech synthesis model (TTS — BYOK, My PCs, Local)",
    "Sprachsynthesemodell (TTS — BYOK, Meine PCs, Lokal)")
add("Realtime / Мультимодальные аудио-модели (прямой аудиоввод + живой режим)",
    "Realtime / multimodal audio models (direct audio input + live mode)",
    "Realtime / multimodale Audiomodelle (direkte Audioeingabe + Live-Modus)")
add("выбрать голос текущей TTS-модели (alloy, Марфа, ElevenLabs…)",
    "pick a voice of the current TTS model (alloy, Marfa, ElevenLabs…)",
    "Stimme des aktuellen TTS-Modells wählen (alloy, Marfa, ElevenLabs…)")
add("обновить каталог голосовых моделей с KEYTRON Prime и других ПК",
    "refresh the voice model catalog from KEYTRON Prime and other PCs",
    "Sprachmodellkatalog von KEYTRON Prime und anderen PCs aktualisieren")
add("Выберите голос для ",
    "Choose a voice for ",
    "Stimme wählen für ")
add("не нагружает VRAM, если есть BYOK или другой ПК",
    "no VRAM load when BYOK or another PC is available",
    "keine VRAM-Last, wenn BYOK oder ein anderer PC verfügbar ist")
add("Режим",
    "Mode",
    "Modus")
add("  управление     зажать Пробел — Push-to-Talk (в непустом поле допишет); нажать Пробел на пустом вводе или Ctrl+G — запись с автостопом; /voice realtime — живые модели",
    "  controls       hold Space — Push-to-Talk (appends to typed text); tap Space on empty input or Ctrl+G — record with auto-stop; /voice realtime — live models",
    "  Steuerung      Leertaste halten — Push-to-Talk (ergänzt vorhandenen Text); Leertaste bei leerer Eingabe tippen oder Ctrl+G — Aufnahme mit Autostopp; /voice realtime — Live-Modelle")
add("Обновляю список голосовых моделей (BYOK, Мои ПК, Realtime)…",
    "Refreshing the voice model list (BYOK, My PCs, Realtime)…",
    "Aktualisiere die Sprachmodellliste (BYOK, Meine PCs, Realtime)…")
add("У текущей модели озвучки нет отдельных голосов для выбора",
    "The current speech model has no separate voices to choose from",
    "Das aktuelle Sprachausgabemodell hat keine wählbaren Stimmen")
add(" · %d голос(ов)",
    " · %d voice(s)",
    " · %d Stimme(n)")
add("Модель озвучки (TTS): ",
    "Speech model (TTS): ",
    "Sprachausgabemodell (TTS): ")
add("[Автовыбор: облако BYOK / Мои ПК → локально]",
    "[Auto: cloud BYOK / My PCs → local]",
    "[Automatisch: Cloud-BYOK / Meine PCs → lokal]")
add("авто (облако/ПК)",
    "auto (cloud/PC)",
    "automatisch (Cloud/PC)")
add("Модель озвучки (TTS): %s · голос %s",
    "Speech model (TTS): %s · voice %s",
    "Sprachausgabemodell (TTS): %s · Stimme %s")
add("распознаю · ",
    "transcribing · ",
    "erkenne · ")
add("[Выключить озвучку TTS]",
    "[Turn off TTS speech]",
    "[TTS-Sprachausgabe ausschalten]")

add("  ввод (STT)     %s (/voice stt — список BYOK / Мои ПК / Realtime)\n",
    "  input (STT)    %s (/voice stt — list of BYOK / My PCs / Realtime)\n",
    "  Eingabe (STT)  %s (/voice stt — Liste BYOK / Meine PCs / Realtime)\n")
add("  вывод (TTS)    %s · %s (/voice tts — список моделей, /voice voice — голос)\n",
    "  output (TTS)   %s · %s (/voice tts — model list, /voice voice — voice)\n",
    "  Ausgabe (TTS)  %s · %s (/voice tts — Modellliste, /voice voice — Stimme)\n")
add("  каталог сети   облако BYOK: %d STT / %d TTS · другие ПК: %d (/voice refresh)\n",
    "  network        cloud BYOK: %d STT / %d TTS · other PCs: %d (/voice refresh)\n",
    "  Netzwerk       Cloud-BYOK: %d STT / %d TTS · andere PCs: %d (/voice refresh)\n")

add("Язык речи: %s (/voice lang ru|en|de|auto|system)",
    "Speech language: %s (/voice lang ru|en|de|auto|system)",
    "Sprache der Rede: %s (/voice lang ru|en|de|auto|system)")

# --- голосовой модуль и визуализатор (/voice, Push-to-Talk по Пробелу) ---
add("Голосовой ввод/вывод и визуализатор: /voice [on|off|tts|auto|stt|record|test|stop]",
    "Voice input/output and visualizer: /voice [on|off|tts|auto|stt|record|test|stop]",
    "Sprachein-/ausgabe und Visualizer: /voice [on|off|tts|auto|stt|record|test|stop]")
add("Пробел", "Space", "Leertaste")
add("зажать — голосовой ввод (Push-to-Talk, в непустом поле допишет); на пустом вводе нажать — запись с автостопом",
    "hold — voice input (Push-to-Talk, appends to typed text); tap on empty input — record with auto-stop",
    "halten — Spracheingabe (Push-to-Talk, ergänzt vorhandenen Text); bei leerer Eingabe tippen — Aufnahme mit Autostopp")
add("голосовой ввод в любой момент (дописать голосом к тексту)",
    "voice input anytime (append speech to current text)",
    "Spracheingabe jederzeit (Sprache an den Text anhängen)")
add("голос и визуализатор (зажать Пробел — говорить)",
    "voice and visualizer (hold Space to speak)",
    "Sprache und Visualizer (Leertaste halten zum Sprechen)")
add("озвучка остановлена", "speech stopped", "Sprachausgabe gestoppt")
add("Микрофон недоступен: ", "Microphone unavailable: ", "Mikrofon nicht verfügbar: ")
add("запись отменена", "recording canceled", "Aufnahme abgebrochen")
add("речь не услышана", "no speech detected", "keine Sprache erkannt")
add("тест визуализатора и аудиоканала", "visualizer and audio channel test", "Visualizer- und Audiokanal-Test")
add("ошибка STT", "STT error", "STT-Fehler")
add("Распознавание речи: ", "Speech recognition: ", "Spracherkennung: ")
add("слов не разобрано", "no words recognized", "keine Wörter erkannt")
add("распознано · ", "recognized · ", "erkannt · ")
add(" 🎙 Удерживайте Пробел и говорите (отпустите — распознать · Esc — отмена)",
    " 🎙 Hold Space and speak (release to transcribe · Esc to cancel)",
    " 🎙 Leertaste halten und sprechen (loslassen zum Erkennen · Esc zum Abbrechen)")
add(" 🎙 Слушаю… говорите (автостоп по паузе · Пробел/Enter — готово · Esc — отмена)",
    " 🎙 Listening… speak now (auto-stop on pause · Space/Enter when done · Esc to cancel)",
    " 🎙 Höre zu… sprechen Sie (Autostopp bei Pause · Leertaste/Enter fertig · Esc Abbruch)")
add(" ◌ Перевожу голос в текст…", " ◌ Transcribing voice to text…", " ◌ Wandle Sprache in Text um…")
add(" 🔊 Озвучиваю ответ агента (Esc или /voice stop — остановить)",
    " 🔊 Speaking agent reply (Esc or /voice stop to stop)",
    " 🔊 Spreche Agentenantwort (Esc oder /voice stop zum Stoppen)")
add("Голосовой модуль и визуализатор включены",
    "Voice module and visualizer enabled",
    "Sprachmodul und Visualizer aktiviert")
add("Голосовой модуль скрыт (/voice on — вернуть)",
    "Voice module hidden (/voice on to restore)",
    "Sprachmodul ausgeblendet (/voice on zum Einblenden)")
add("Голосовой вывод (TTS) выключен", "Voice output (TTS) disabled", "Sprachausgabe (TTS) deaktiviert")
add("Автоотправка распознанной речи включена",
    "Auto-send for transcribed speech enabled",
    "Automatisches Senden erkannter Sprache aktiviert")
add("Автоотправка выключена: распознанный текст помещается в поле ввода",
    "Auto-send disabled: transcribed text is placed in the input box",
    "Automatisches Senden deaktiviert: erkannter Text landet im Eingabefeld")
add("Движок распознавания (STT): ", "Speech recognition engine (STT): ", "Spracherkennungs-Engine (STT): ")
add("остановлено", "stopped", "gestoppt")
add("Голосовой модуль связи Allan\n", "Allan Voice Communication Module\n", "Allan-Sprachkommunikationsmodul\n")
add("включён", "enabled", "aktiviert")
add("выключен", "disabled", "deaktiviert")
add("выключена (текст в поле ввода)", "disabled (text placed in input)", "deaktiviert (Text im Eingabefeld)")
add("включена (сразу отправляет агенту)", "enabled (sends immediately to agent)", "aktiviert (sendet sofort an den Agenten)")
add("  панель внизу   %s (/voice on|off)\n", "  bottom dock    %s (/voice on|off)\n", "  Leiste unten   %s (/voice on|off)\n")
add("  автоотправка   %s (/voice auto)\n", "  auto-send      %s (/voice auto)\n", "  Auto-Senden    %s (/voice auto)\n")
add("демо-сигнал для проверки спектра и эквалайзера",
    "demo signal to test the spectrum and equalizer",
    "Demosignal zum Testen von Spektrum und Equalizer")
add("начать или остановить запись голоса с микрофона",
    "start or stop voice recording from the microphone",
    "Sprachaufnahme vom Mikrofon starten oder stoppen")
add("переключить автоотправку после распознавания",
    "toggle auto-send after speech recognition",
    "automatisches Senden nach Spracherkennung umschalten")
add("остановить текущую запись или озвучку",
    "stop current recording or speech playback",
    "aktuelle Aufnahme oder Sprachausgabe stoppen")
add("показать панель связи и визуализатор под полем ввода",
    "show the comms dock and visualizer under the input box",
    "Kommunikationsleiste und Visualizer unter dem Eingabefeld anzeigen")
add("скрыть панель связи под полем ввода",
    "hide the comms dock under the input box",
    "Kommunikationsleiste unter dem Eingabefeld ausblenden")
add("показать состояние голосового модуля",
    "show voice module status",
    "Status des Sprachmoduls anzeigen")


add("  ввод (STT)     недоступен в Termux: нет доступа к микрофону\n",
    "  input (STT)    not available in Termux: no microphone access\n",
    "  Eingabe (STT)  in Termux nicht verfügbar: kein Mikrofonzugriff\n")
add(" 🔊 Ответы озвучиваются · голосовой ввод в Termux недоступен · /voice tts — выбор голоса",
    " 🔊 Replies are spoken · voice input is not available in Termux · /voice tts — pick a voice",
    " 🔊 Antworten werden vorgelesen · Spracheingabe in Termux nicht verfügbar · /voice tts — Stimme wählen")
# --- MCP (allan mcp, /mcp) ---
add(" · инструментов: %d, ~%d токенов", " · tools: %d, ~%d tokens", " · Werkzeuge: %d, ~%d Tokens")
add(" · скрыто до load_tools: %d", " · hidden until load_tools: %d", " · bis load_tools verborgen: %d")
add("MCP-серверы: состояние и инструменты (настройка: allan mcp)",
    "MCP servers: state and tools (setup: allan mcp)",
    "MCP-Server: Zustand und Werkzeuge (Einrichtung: allan mcp)")
add("MCP-серверы (настройка: allan mcp, ~/.allan/config.toml)\n",
    "MCP servers (setup: allan mcp, ~/.allan/config.toml)\n",
    "MCP-Server (Einrichtung: allan mcp, ~/.allan/config.toml)\n")
add('allan mcp — внешние MCP-серверы: их инструменты получает агент\n\n  allan mcp list                         серверы, состояние и инструменты\n  allan mcp add <имя> <команда> [арг…]   stdio-сервер (запускается Allan)\n  allan mcp add <имя> <url> [--sse]      HTTP-сервер (streamable HTTP или старый SSE)\n  allan mcp rm <имя>                     удалить сервер\n  allan mcp enable|disable <имя>         включить или выключить, не удаляя\n  allan mcp load <имя> auto|always|deferred\n                                         когда модель видит его инструменты\n  allan mcp import claude [--enable]     забрать серверы из ~/.claude.json\n                                         (по умолчанию выключенными)\n\nСерверы хранятся в ~/.allan/config.toml, секция [mcp.<имя>]: command, args,\nenv, url, transport, headers, tools (список разрешённых), disabled, timeout.\nВ env и headers можно ссылаться на переменные окружения: ${NAME}.\nИнструменты видны агенту как mcp__<сервер>__<инструмент>. Схемы занимают\nконтекст в каждом запросе, поэтому по умолчанию (load = auto) они показываются\nсразу, только пока все такие серверы вместе легче 4000 токенов\n([tools] mcp_auto_tokens). Иначе модель видит лишь каталог и сама подгружает\nнужное инструментом load_tools. always — всегда сразу, deferred — только по\nтребованию.\n',
    'allan mcp — external MCP servers: the agent gets their tools\n\n  allan mcp list                         servers, state and tools\n  allan mcp add <name> <command> [arg…]  stdio server (Allan starts it)\n  allan mcp add <name> <url> [--sse]     HTTP server (streamable HTTP or legacy SSE)\n  allan mcp rm <name>                    remove a server\n  allan mcp enable|disable <name>        turn on or off without removing\n  allan mcp load <name> auto|always|deferred\n                                         when the model sees its tools\n  allan mcp import claude [--enable]     take servers from ~/.claude.json\n                                         (disabled by default)\n\nServers are kept in ~/.allan/config.toml, section [mcp.<name>]: command, args,\nenv, url, transport, headers, tools (allow list), disabled, timeout.\nenv and headers may refer to environment variables: ${NAME}.\nThe agent sees the tools as mcp__<server>__<tool>. Schemas take context in\nevery request, so by default (load = auto) they are shown at once only while\nall such servers together weigh less than 4000 tokens\n([tools] mcp_auto_tokens). Otherwise the model sees just a catalog and loads\nwhat it needs with the load_tools tool. always — shown at once, deferred —\nonly on demand.\n',
    'allan mcp — externe MCP-Server: der Agent erhält ihre Werkzeuge\n\n  allan mcp list                         Server, Zustand und Werkzeuge\n  allan mcp add <name> <befehl> [arg…]   stdio-Server (Allan startet ihn)\n  allan mcp add <name> <url> [--sse]     HTTP-Server (Streamable HTTP oder altes SSE)\n  allan mcp rm <name>                    Server entfernen\n  allan mcp enable|disable <name>        ein- oder ausschalten, ohne zu entfernen\n  allan mcp load <name> auto|always|deferred\n                                         wann das Modell seine Werkzeuge sieht\n  allan mcp import claude [--enable]     Server aus ~/.claude.json übernehmen\n                                         (standardmäßig ausgeschaltet)\n\nServer stehen in ~/.allan/config.toml, Abschnitt [mcp.<name>]: command, args,\nenv, url, transport, headers, tools (erlaubte Liste), disabled, timeout.\nIn env und headers kann man auf Umgebungsvariablen verweisen: ${NAME}.\nDer Agent sieht die Werkzeuge als mcp__<server>__<werkzeug>. Schemas belegen\nin jeder Anfrage Kontext, daher werden sie standardmäßig (load = auto) nur\nsofort gezeigt, solange alle solchen Server zusammen unter 4000 Tokens liegen\n([tools] mcp_auto_tokens). Sonst sieht das Modell nur einen Katalog und lädt\nBenötigtes mit dem Werkzeug load_tools nach. always — immer sofort,\ndeferred — nur bei Bedarf.\n')
add('MCP-сервер %s добавлен. Проверить: allan mcp list\n',
    'MCP server %s added. Check: allan mcp list\n',
    'MCP-Server %s hinzugefügt. Prüfen: allan mcp list\n')
add('нет MCP-сервера %s\n',
    'no MCP server %s\n',
    'kein MCP-Server %s\n')
add('Импортировано из Claude: %d (уже были: %d).\n',
    'Imported from Claude: %d (already present: %d).\n',
    'Aus Claude importiert: %d (bereits vorhanden: %d).\n')
add('Серверы добавлены выключенными. Включить нужные: allan mcp enable <имя> …',
    'Servers were added disabled. Enable the ones you need: allan mcp enable <name> …',
    'Server wurden ausgeschaltet hinzugefügt. Benötigte einschalten: allan mcp enable <name> …')
add('MCP-серверов нет. Добавить: allan mcp add <имя> <команда|url>, или allan mcp import claude',
    'No MCP servers. Add one: allan mcp add <name> <command|url>, or allan mcp import claude',
    'Keine MCP-Server. Hinzufügen: allan mcp add <name> <befehl|url> oder allan mcp import claude')
add('подключается',
    'connecting',
    'verbindet')
add('готов',
    'ready',
    'bereit')
add('ошибка',
    'error',
    'Fehler')
add('выключен',
    'disabled',
    'ausgeschaltet')


def go_string(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n").replace("\t", "\\t") + '"'


# --- /mcp panel ---
add("MCP %s: загрузка %s (сервер выключен)", "MCP %s: load %s (server disabled)", "MCP %s: Laden %s (Server ausgeschaltet)")
add("MCP-серверы: включить, выключить, переподключить, инструменты (/mcp list — текстом)", "MCP servers: enable, disable, reconnect, tools (/mcp list — as text)", "MCP-Server: ein-/ausschalten, neu verbinden, Werkzeuge (/mcp list — als Text)")
add("Ошибки", "Errors", "Fehler")
add("Подключаются", "Connecting", "Verbinden")
add("Готовы", "Ready", "Bereit")
add("Выключены", "Disabled", "Ausgeschaltet")
add(" · %d инстр. · ~%d ток.", " · %d tools · ~%d tok.", " · %d Werkz. · ~%d Tok.")
add(" · скрыто %d", " · hidden %d", " · verborgen %d")
add("MCP-серверы · Enter — управление", "MCP servers · Enter — manage", "MCP-Server · Enter — verwalten")
add("Включить", "Enable", "Einschalten")
add("Выключить", "Disable", "Ausschalten")
add("инструменты пропадут у модели", "the model loses its tools", "das Modell verliert die Werkzeuge")
add("Переподключить", "Reconnect", "Neu verbinden")
add("Инструменты (%d)", "Tools (%d)", "Werkzeuge (%d)")
add("~%d токенов схем", "~%d schema tokens", "~%d Schema-Tokens")
add("Показать ошибку целиком", "Show full error", "Ganzen Fehler zeigen")
add("сразу, пока все такие серверы лёгкие, иначе по требованию", "at once while all such servers are light, otherwise on demand", "sofort, solange alle solchen Server leicht sind, sonst bei Bedarf")
add("схемы в каждом запросе", "schemas in every request", "Schemas in jeder Anfrage")
add("только по требованию через load_tools", "only on demand via load_tools", "nur bei Bedarf über load_tools")
add("Загрузка: ", "Load: ", "Laden: ")
add("Когда модель видит инструменты", "When the model sees the tools", "Wann das Modell die Werkzeuge sieht")
add("Удалить из конфига", "Remove from config", "Aus der Konfiguration entfernen")
add("← К списку серверов", "← Back to servers", "← Zurück zu den Servern")
add("%s — инструменты (у модели: %s):\n  ", "%s — tools (for the model: %s):\n  ", "%s — Werkzeuge (für das Modell: %s):\n  ")
add("<имя>", "<name>", "<name>")
add("Не удалось сохранить конфиг: ", "Could not save config: ", "Konfiguration konnte nicht gespeichert werden: ")
add("MCP %s удалён из конфига", "MCP %s removed from config", "MCP %s aus der Konfiguration entfernt")
add("MCP %s выключен, его инструменты убраны", "MCP %s disabled, its tools removed", "MCP %s ausgeschaltet, Werkzeuge entfernt")
add("MCP %s: подключаюсь…", "MCP %s: connecting…", "MCP %s: verbinde…")
add("MCP %s готов · инструментов: %d, ~%d токенов", "MCP %s ready · tools: %d, ~%d tokens", "MCP %s bereit · Werkzeuge: %d, ~%d Tokens")
add("MCP %s не подключился: %s", "MCP %s failed to connect: %s", "MCP %s konnte nicht verbinden: %s")
add("MCP %s всё ещё подключается — проверить: /mcp", "MCP %s is still connecting — check: /mcp", "MCP %s verbindet noch — prüfen: /mcp")

# --- /think ---
add("Уровень размышлений модели: off, low, medium, high, max (/think show — последние рассуждения)", "Model reasoning level: off, low, medium, high, max (/think show — last reasoning)", "Denktiefe des Modells: off, low, medium, high, max (/think show — letzte Überlegungen)")
add("Размышления", "Reasoning", "Überlegungen")
add("  │ … ещё %d строк · /think show — целиком", "  │ … %d more lines · /think show — full text", "  │ … noch %d Zeilen · /think show — vollständig")
add("как решит провайдер (параметр не передаётся)", "provider default (parameter not sent)", "Standard des Anbieters (Parameter wird nicht gesendet)")
add("не размышлять, где модель это позволяет (у Claude — минимум)", "no reasoning where the model allows it (minimum for Claude)", "kein Nachdenken, wo das Modell es erlaubt (bei Claude Minimum)")
add("коротко: быстрее и дешевле", "brief: faster and cheaper", "kurz: schneller und günstiger")
add("обычная глубина", "normal depth", "normale Tiefe")
add("глубоко: дольше и дороже", "deep: slower and pricier", "tief: langsamer und teurer")
add("максимум, что умеет модель", "the most the model can do", "das Maximum des Modells")
add("Рассуждений пока не было: модель их не отдаёт или ещё не отвечала", "No reasoning yet: the model does not return it or has not answered", "Noch keine Überlegungen: das Modell liefert sie nicht oder hat noch nicht geantwortet")
add("Рассуждения модели:\n", "Model reasoning:\n", "Überlegungen des Modells:\n")
add("Уровни: off, low, medium, high, max, default; /think show — последние рассуждения", "Levels: off, low, medium, high, max, default; /think show — last reasoning", "Stufen: off, low, medium, high, max, default; /think show — letzte Überlegungen")
add("Размышления · %s/%s", "Reasoning · %s/%s", "Überlegungen · %s/%s")
add("Размышления для %s: как решит провайдер", "Reasoning for %s: provider default", "Überlegungen für %s: Standard des Anbieters")
add("Размышления для %s: %s — но этот провайдер уровень не принимает", "Reasoning for %s: %s — but this provider does not take a level", "Überlegungen für %s: %s — aber dieser Anbieter nimmt keine Stufe an")
add("Размышления для %s: %s. Если модель не умеет уровни, Allan молча отправит запрос без него", "Reasoning for %s: %s. If the model has no levels, Allan quietly sends the request without it", "Überlegungen für %s: %s. Kennt das Modell keine Stufen, sendet Allan die Anfrage still ohne")
add("Модель не ответила за 15 минут. Большие бесплатные модели (например, на NVIDIA) иногда стоят в очереди дольше — повтори запрос или смени модель: /model",
    "The model did not answer within 15 minutes. Large free models (e.g. on NVIDIA) sometimes queue longer — retry or switch models: /model",
    "Das Modell hat nicht innerhalb von 15 Minuten geantwortet. Große kostenlose Modelle (z. B. bei NVIDIA) stehen manchmal länger in der Warteschlange — erneut versuchen oder Modell wechseln: /model")

# --- expandable think/tools/compact, busy typing/queue/steering, /memory, /lang, dynamic MCP ---
add("Продолжить сессию: /resume [id] (без аргументов — список последних)",
    "Resume a session: /resume [id] (no arguments — interactive list)",
    "Sitzung fortsetzen: /resume [id] (ohne Argument — Auswahlliste)")
add("Язык интерфейса: ru, en, de (без аргументов — выбор)",
    "Interface language: ru, en, de (no arguments — picker)",
    "Sprache der Oberfläche: ru, en, de (ohne Argument — Auswahl)")
add("Развернуть/свернуть рассуждения, вызовы инструментов и сводки /compact (Ctrl+E / Ctrl+O)",
    "Expand or collapse reasoning, tool calls and /compact summaries (Ctrl+E / Ctrl+O)",
    "Überlegungen, Werkzeugaufrufe und /compact-Karten auf-/zuklappen (Ctrl+E / Ctrl+O)")
add("Память и факты: /memory [facts|add|search|del]",
    "Memory and facts: /memory [facts|add|search|del]",
    "Speicher und Fakten: /memory [facts|add|search|del]")
add("MCP-серверы: управление, /mcp list, /mcp reload, /mcp add",
    "MCP servers: manage, /mcp list, /mcp reload, /mcp add",
    "MCP-Server: verwalten, /mcp list, /mcp reload, /mcp add")
add("отправить; пока агент работает — уточнение (после инструмента) или в очередь; в подсказке — выполнить команду",
    "send; while the agent works — a correction (after the tool) or to the queue; in the suggestion — run the command",
    "senden; während der Agent arbeitet — eine Korrektur (nach dem Werkzeug) oder in die Warteschlange; im Vorschlag — Befehl ausführen")
add("перебить агента новым сообщением: недописанный ответ остаётся (или /now <текст>)",
    "cut the agent off with a new message: the unfinished reply stays (or /now <text>)",
    "Agenten mit einer neuen Nachricht unterbrechen: die unfertige Antwort bleibt (oder /now <Text>)")
add("развернуть или свернуть все рассуждения, вызовы инструментов и /compact",
    "expand or collapse all reasoning, tool calls and /compact cards",
    "alle Überlegungen, Werkzeugaufrufe und /compact-Karten auf- oder zuklappen")
add("выбрать конкретный блок рассуждений или инструмента для разворачивания",
    "pick a specific reasoning or tool block to expand/collapse",
    "einen bestimmten Überlegungs- oder Werkzeugblock zum Auf-/Zuklappen wählen")
add("выбор в подсказке или списке; на пустом вводе — править очередь или история ввода",
    "move in popup/list; on empty input — edit queued message or walk input history",
    "in Liste bewegen; bei leerer Eingabe — Warteschlange bearbeiten oder Eingabehistorie")
add("Рассуждения", "Reasoning", "Überlegungen")
add("%d строк", "%d lines", "%d Zeilen")
add("Вызовы инструментов", "Tool calls", "Werkzeugaufrufe")
add("Сжатие контекста", "Context compaction", "Kontextverdichtung")
add("Контекст сжат", "Context compacted", "Kontext verdichtet")
add("Пока нет блоков рассуждений, вызовов инструментов или сжатий для просмотра.",
    "No reasoning, tool call, or compaction blocks to inspect yet.",
    "Noch keine Überlegungen, Werkzeugaufrufe oder Verdichtungen zum Ansehen.")
add("Просмотр блоков · Enter — развернуть/свернуть · Ctrl+O — все",
    "Inspect blocks · Enter — toggle · Ctrl+O — toggle all",
    "Blöcke prüfen · Enter — umschalten · Ctrl+O — alle umschalten")
add("⏳ В очереди (%d)", "⏳ Queued (%d)", "⏳ In Warteschlange (%d)")
add("↑ — вернуть в ввод · Alt+Enter — перебить",
    "↑ — edit last · Alt+Enter — interrupt",
    "↑ — bearbeiten · Alt+Enter — unterbrechen")
add("… и ещё %d", "… and %d more", "… und %d weitere")
add("Память включена\nsession=%s\ndb=%s\nсессий=%d · фактов=%d\nchromadb=%s\ntool_calls=%d · tokens_in=%d · tokens_out=%d\n\nКоманды: /memory facts | /memory add <текст> | /memory search <запрос> | /memory del <id>",
    "Memory enabled\nsession=%s\ndb=%s\nsessions=%d · facts=%d\nchromadb=%s\ntool_calls=%d · tokens_in=%d · tokens_out=%d\n\nCommands: /memory facts | /memory add <text> | /memory search <query> | /memory del <id>",
    "Speicher aktiv\nsession=%s\ndb=%s\nSitzungen=%d · Fakten=%d\nchromadb=%s\ntool_calls=%d · tokens_in=%d · tokens_out=%d\n\nBefehle: /memory facts | /memory add <Text> | /memory search <Suche> | /memory del <id>")
add("Сохранённых фактов пока нет. Добавить: /memory add <текст>",
    "No saved facts yet. Add one: /memory add <text>",
    "Noch keine gespeicherten Fakten. Hinzufügen: /memory add <Text>")
add("Сохранённые факты:\n", "Saved facts:\n", "Gespeicherte Fakten:\n")
add("Использование: /memory add <факт>", "Usage: /memory add <fact>", "Verwendung: /memory add <Fakt>")
add("Факт сохранён в память и будет подтягиваться в похожих задачах.",
    "Fact saved to memory and will be recalled in relevant tasks.",
    "Fakt gespeichert und wird bei passenden Aufgaben eingeblendet.")
add("Использование: /memory search <запрос>", "Usage: /memory search <query>", "Verwendung: /memory search <Suche>")
add("По этому запросу в фактах ничего не найдено.", "No matching facts found.", "Keine passenden Fakten gefunden.")
add("Использование: /memory del <id>", "Usage: /memory del <id>", "Verwendung: /memory del <id>")
add("Нужен числовой id факта (посмотреть: /memory facts)",
    "Need a numeric fact id (see /memory facts)",
    "Numerische Fakt-ID erforderlich (siehe /memory facts)")
add("Факт #%d удалён.", "Fact #%d deleted.", "Fakt #%d gelöscht.")
add("Подкоманды /memory: facts, add, search, del",
    "/memory subcommands: facts, add, search, del",
    "/memory Unterbefehle: facts, add, search, del")
add("Язык интерфейса", "Interface language", "Sprache der Oberfläche")
add("Нет сохранённых сессий", "No saved sessions", "Keine gespeicherten Sitzungen")
add("%d сообщ.", "%d msgs", "%d Nachr.")
add("Продолжить сессию · Enter — выбрать", "Resume session · Enter — choose", "Sitzung fortsetzen · Enter — wählen")
add("Конфиг MCP перечитан с диска без перезапуска.\n",
    "MCP config reloaded from disk without restarting.\n",
    "MCP-Konfiguration ohne Neustart neu geladen.\n")
add("Использование: /mcp add <имя> <команда [арг…] | url [--sse]>",
    "Usage: /mcp add <name> <command [args…] | url [--sse]>",
    "Verwendung: /mcp add <Name> <Befehl [Arg…] | URL [--sse]>")
add("MCP %s добавлен, подключаюсь…", "MCP %s added, connecting…", "MCP %s hinzugefügt, verbinde…")
add("MCP %s: режим загрузки → %s (применено на лету)",
    "MCP %s: load policy → %s (applied live)",
    "MCP %s: Lademodus → %s (live übernommen)")
add("вывод (%d строк) · Ctrl+O — свернуть", "output (%d lines) · Ctrl+O — collapse", "Ausgabe (%d Zeilen) · Ctrl+O — zuklappen")
add("… ещё %d строк скрыто для защиты терминала", "… %d more lines hidden to protect the terminal", "… %d weitere Zeilen zum Schutz des Terminals ausgeblendet")
add("    … ещё %d строк · Ctrl+O — развернуть", "    … %d more lines · Ctrl+O — expand", "    … noch %d Zeilen · Ctrl+O — aufklappen")
add("аргументы", "arguments", "Argumente")
add("Ctrl+O — развернуть", "Ctrl+O — expand", "Ctrl+O — aufklappen")
add("Ctrl+O — свернуть", "Ctrl+O — collapse", "Ctrl+O — zuklappen")
add("  │ … ещё %d строк · Ctrl+O — развернуть", "  │ … %d more lines · Ctrl+O — expand", "  │ … noch %d Zeilen · Ctrl+O — aufklappen")
add("сообщений: %d → %d · токены: ~%s → ~%s (−%d%%)",
    "messages: %d → %d · tokens: ~%s → ~%s (−%d%%)",
    "Nachrichten: %d → %d · Tokens: ~%s → ~%s (−%d%%)")
add("… ещё %d строк · Ctrl+O — развернуть", "… %d more lines · Ctrl+O — expand", "… noch %d Zeilen · Ctrl+O — aufklappen")
add("Enter — в очередь · Alt+Enter — перебить · Esc — стоп",
    "Enter — queue · Alt+Enter — interrupt · Esc — stop",
    "Enter — einreihen · Alt+Enter — unterbrechen · Esc — stopp")
add("Остановлено (очередь из %d сообщ. на паузе: ↑ — вернуть, /queue clear — очистить)",
    "Stopped (%d queued msg(s) paused: ↑ to edit, /queue clear to drop)",
    "Angehalten (%d Nachricht(en) in Warteschlange pausiert: ↑ bearbeiten, /queue clear leeren)")
add("Русский", "Русский", "Русский")
add("показать сохранённые факты", "show saved facts", "gespeicherte Fakten anzeigen")
add("запомнить факт", "remember a fact", "Fakt merken")
add("поиск по фактам", "search saved facts", "Fakten durchsuchen")
add("удалить факт по id", "delete a fact by id", "Fakt per ID löschen")
add("состояние серверов текстом", "server status as text", "Serverstatus als Text")
add("перечитать config.toml без перезапуска", "reload config.toml without restarting", "config.toml ohne Neustart neu laden")
add("добавить MCP-сервер на лету", "add an MCP server live", "MCP-Server live hinzufügen")
add("⚡ Уточнение передано — агент учтёт его сразу после текущего инструмента.",
    "⚡ Follow-up injected — the agent will pick it up right after the current tool.",
    "⚡ Hinweis übergeben — der Agent berücksichtigt ihn direkt nach dem aktuellen Werkzeug.")
add("⚡ Перебиваю текущий запрос…", "⚡ Interrupting current request…", "⚡ Laufende Anfrage wird unterbrochen…")
add("Эта облачная модель платная на вашем тарифе Ollama — выберите другую: /model",
    "This cloud model is paid on your Ollama plan — pick another: /model",
    "Dieses Cloud-Modell ist in Ihrem Ollama-Tarif kostenpflichtig — wählen Sie ein anderes: /model")
add("Очередь сообщений очищена.", "Message queue cleared.", "Nachrichtenwarteschlange geleert.")
add("Очередь сообщений пуста.", "Message queue is empty.", "Nachrichtenwarteschlange ist leer.")
add("В очереди (%d):\n", "Queued (%d):\n", "In Warteschlange (%d):\n")
add("Очистить: /queue clear", "Clear: /queue clear", "Leeren: /queue clear")
add("переключить язык (ru / en / de)", "switch language (ru / en / de)", "Sprache wechseln (ru / en / de)")
add("развернуть/свернуть рассуждения и инструменты", "expand/collapse reasoning and tools", "Überlegungen und Werkzeuge auf-/zuklappen")
add("выбрать конкретный блок для просмотра", "pick a block to inspect", "einen Block zum Prüfen wählen")
add("токенов", "tokens", "Tokens")
add("флаг %s требует значение\n", "flag %s requires a value\n", "Flag %s erfordert einen Wert\n")
add("неизвестный флаг: %s\n", "unknown flag: %s\n", "unbekanntes Flag: %s\n")
add("процесс %d ещё не завершился после SIGTERM — pid-файл сохранён\n",
    "process %d is still running after SIGTERM — pid file kept\n",
    "Prozess %d läuft nach SIGTERM noch — PID-Datei behalten\n")

# --- modal overlays, redesigned /usage, slash popup ---
add("Расход: эта сессия, контекст, сегодня, месяц, год и балансы",
    "Spending: this session, context, today, month, year and balances",
    "Verbrauch: diese Sitzung, Kontext, heute, Monat, Jahr und Guthaben")
add("Очередь сообщений: показать или /queue clear",
    "Message queue: show or /queue clear",
    "Nachrichtenwarteschlange: anzeigen oder /queue clear")
add("Память", "Memory", "Speicher")
add("Память · факты", "Memory · facts", "Speicher · Fakten")
add("Память · поиск", "Memory · search", "Speicher · Suche")
add("MCP-серверы", "MCP servers", "MCP-Server")
add("Esc / Enter / q — закрыть", "Esc / Enter / q — close", "Esc / Enter / q — schließen")
add("↑↓ / колесо — прокрутка · ", "↑↓ / wheel — scroll · ", "↑↓ / Rad — scrollen · ")
add("r — обновить · ", "r — refresh · ", "r — aktualisieren · ")
add("Расход и контекст", "Usage & context", "Verbrauch & Kontext")
add("развернуть последние рассуждения", "expand last reasoning", "letzte Überlegungen aufklappen")
add("показать навык по id", "show skill by id", "Fähigkeit per ID anzeigen")
add("удалить навык по id", "delete skill by id", "Fähigkeit per ID löschen")
add("экспорт навыков в JSON", "export skills as JSON", "Fähigkeiten als JSON exportieren")
add("очистить очередь сообщений", "clear message queue", "Nachrichtenwarteschlange leeren")
add("Справка", "Help", "Hilfe")
add("Очередь сообщений", "Message queue", "Nachrichtenwarteschlange")
add("Доступные инструменты", "Available tools", "Verfügbare Werkzeuge")
add("Конфигурация", "Configuration", "Konfiguration")
add("План агента", "Agent plan", "Agentenplan")
add("Навыки", "Skills", "Fähigkeiten")
add("API-провайдеры и ключи", "API providers & keys", "API-Anbieter & Schlüssel")
add("API-провайдеры", "API providers", "API-Anbieter")
add("  %d из %d · ↑↓ выбор · Tab дополнить · Enter выполнить",
    "  %d of %d · ↑↓ move · Tab complete · Enter run",
    "  %d von %d · ↑↓ wählen · Tab ergänzen · Enter ausführen")
add("Сжатие контекста (/compact)", "Context compaction (/compact)", "Kontextverdichtung (/compact)")
add("Сейчас в истории %d сообщ. (~%s токенов).\n\nДля /compact нужно минимум 3 сообщения: последние 2 всегда сохраняются дословно, а более старые сворачиваются в сводку.",
    "History currently has %d msg(s) (~%s tokens).\n\n/compact needs at least 3 messages: the last 2 stay verbatim, and older ones are condensed into a summary.",
    "Der Verlauf enthält derzeit %d Nachr. (~%s Tokens).\n\n/compact benötigt mindestens 3 Nachrichten: die letzten 2 bleiben wörtlich erhalten, ältere werden verdichtet.")
add("Сессия · с %s (%s)", "Session · since %s (%s)", "Sitzung · seit %s (%s)")
add("ходов %d · токены %s → %s · инструменты %d",
    "turns %d · tokens %s → %s · tools %d",
    "Züge %d · Tokens %s → %s · Werkzeuge %d")
add("Контекст диалога", "Conversation context", "Gesprächskontext")
add("  сообщений в истории: %d · оценка: ~%s ток.",
    "  messages in history: %d · estimate: ~%s tok.",
    "  Nachrichten im Verlauf: %d · Schätzung: ~%s Tok.")
add("· /compact готов", "· /compact ready", "· /compact bereit")
add("· для /compact нужно от 3 сообщений", "· /compact needs 3+ messages", "· /compact ab 3 Nachrichten")
add("◌ Загружаю статистику KEYTRON Prime и балансы провайдеров…",
    "◌ Loading KEYTRON Prime stats and provider balances…",
    "◌ Lade KEYTRON-Prime-Statistik und Guthaben…")
add("эта сессия: %s", "this session: %s", "diese Sitzung: %s")
add("не ответил: %v", "no response: %v", "keine Antwort: %v")
add("не подключено (%s)", "not connected (%s)", "nicht verbunden (%s)")
add("Балансы", "Balances", "Guthaben")
add("балансы не найдены", "no balances reported", "keine Guthaben gefunden")
add("Остаток сообщают DeepSeek, OpenRouter и ElevenLabs; у остальных — только в их кабинетах.",
    "DeepSeek, OpenRouter and ElevenLabs report balances; others only in their dashboards.",
    "DeepSeek, OpenRouter und ElevenLabs melden das Restguthaben; andere nur im Kundenkonto.")

# --- streaming replies, steering and web search (/web) ---
add("Allan размышляет", "Allan is thinking", "Allan überlegt")
add("Allan отвечает", "Allan is answering", "Allan antwortet")
add("Выполняю инструменты", "Running tools", "Werkzeuge laufen")
add("остановлено — Esc", "stopped — Esc", "angehalten — Esc")
add("перебить агента этим сообщением", "cut the agent off with this message", "Agenten mit dieser Nachricht unterbrechen")
add("пока агент работает — уточнение: он увидит его сразу",
    "while the agent works — a correction: it sees it right away",
    "während der Agent arbeitet — eine Korrektur: er sieht sie sofort")
add("Поиск в интернете: /web <запрос>, /web engine <searxng|brave|both|ygg|all|auto>, on/off, limit",
    "Web search: /web <query>, /web engine <searxng|brave|both|ygg|all|auto>, on/off, limit",
    "Websuche: /web <Anfrage>, /web engine <searxng|brave|both|ygg|all|auto>, on/off, limit")
add("поиск в интернете: /web <запрос>, движок, вкл/выкл",
    "web search: /web <query>, engine, on/off",
    "Websuche: /web <Anfrage>, Suchmaschine, ein/aus")
add("включить инструмент web_search", "enable the web_search tool", "das Werkzeug web_search aktivieren")
add("выключить автоматический поиск — /web <запрос> остаётся",
    "turn off automatic search — /web <query> stays",
    "automatische Suche aus — /web <Anfrage> bleibt")
add("движок по умолчанию", "default engine", "Standard-Suchmaschine")
add("сколько результатов возвращать (1..20)", "how many results to return (1..20)", "wie viele Ergebnisse zurückgeben (1..20)")
add("Веб-поиск", "Web search", "Websuche")
add("Состояние", "State", "Status")
add("Двигатель", "Engine", "Suchmaschine")
add("Включён", "Enabled", "Aktiviert")
add("Выключен", "Disabled", "Deaktiviert")
add("вкл", "on", "ein")
add("выкл", "off", "aus")
add("модель сама решает, когда искать", "the model decides when to search", "das Modell entscheidet selbst, wann gesucht wird")
add("только по /web <запрос>", "only on /web <query>", "nur bei /web <Anfrage>")
add("свой SearXNG на сервере — бесплатно", "own SearXNG on the server — free", "eigenes SearXNG auf dem Server — kostenlos")
add("Brave Search API — платно после бесплатного лимита",
    "Brave Search API — paid after the free allowance",
    "Brave Search API — nach dem Freikontingent kostenpflichtig")
add("SearXNG и Brave вместе", "SearXNG and Brave together", "SearXNG und Brave zusammen")
add("сеть Yggdrasil — бесплатно, но медленно", "Yggdrasil network — free, but slow", "Yggdrasil-Netz — kostenlos, aber langsam")
add("все двигатели сразу", "all engines at once", "alle Suchmaschinen auf einmal")
add("как на сайте: Brave, если есть ключ, иначе SearXNG",
    "as on the site: Brave if there is a key, otherwise SearXNG",
    "wie auf der Website: Brave, wenn ein Schlüssel da ist, sonst SearXNG")
add("Движок: /web engine <имя>", "Engine: /web engine <name>", "Suchmaschine: /web engine <Name>")
add("Неизвестный движок: %s. Доступны: %s.", "Unknown engine: %s. Available: %s.", "Unbekannte Suchmaschine: %s. Verfügbar: %s.")
add("Движок веб-поиска: %s — %s", "Web search engine: %s — %s", "Suchmaschine für die Websuche: %s — %s")
add("Веб-поиск возвращает %d результатов.", "Web search returns %d results.", "Die Websuche liefert %d Ergebnisse.")
add("Сколько результатов возвращать: число от 1 до 20, получено %s.",
    "How many results to return: a number from 1 to 20, got %s.",
    "Wie viele Ergebnisse zurückgegeben werden: eine Zahl von 1 bis 20, erhalten: %s.")
add("Инструмент web_search включён: модель сама ищет, когда вопросу нужны свежие данные.",
    "The web_search tool is on: the model searches on its own when a question needs fresh data.",
    "Das Werkzeug web_search ist an: das Modell sucht von selbst, wenn eine Frage frische Daten braucht.")
add("Автоматический веб-поиск выключен: модель не ищет сама, /web <запрос> по-прежнему работает.",
    "Automatic web search is off: the model does not search on its own, /web <query> still works.",
    "Automatische Websuche ist aus: das Modell sucht nicht von selbst, /web <Anfrage> funktioniert weiter.")
add("Для поиска нужен ключ KEYTRON Prime: allan connect (связать машину) или allan key set keytron.",
    "Searching needs a KEYTRON Prime key: allan connect (link the machine) or allan key set keytron.",
    "Für die Suche ist ein KEYTRON-Prime-Schlüssel nötig: allan connect (Maschine verknüpfen) oder allan key set keytron.")
add("Веб-поиск идёт через KEYTRON Prime, а ключа у этого агента нет. Свяжите машину (allan connect) или задайте ключ: allan key set keytron",
    "Web search goes through KEYTRON Prime, and this agent has no key. Link the machine (allan connect) or set a key: allan key set keytron",
    "Die Websuche läuft über KEYTRON Prime, und dieser Agent hat keinen Schlüssel. Maschine verknüpfen (allan connect) oder Schlüssel setzen: allan key set keytron")
add("ключ KEYTRON Prime есть", "KEYTRON Prime key present", "KEYTRON-Prime-Schlüssel vorhanden")
add("ключа KEYTRON Prime нет", "no KEYTRON Prime key", "kein KEYTRON-Prime-Schlüssel")

# --- pairing status (internal/link) and the connect prompt ---
add("Машина не связана с KEYTRON Prime.", "This machine is not linked to KEYTRON Prime.", "Diese Maschine ist nicht mit KEYTRON Prime verknüpft.")
add("сервер     %s\n", "server     %s\n", "Server     %s\n")
add("имя        %s\n", "name       %s\n", "Name       %s\n")
add("worker id  %s\n", "worker id  %s\n", "Worker-ID  %s\n")
add("хост       %s\n", "host       %s\n", "Host       %s\n")
add("привязан   неизвестно когда\n", "linked     at an unknown time\n", "verknüpft  Zeitpunkt unbekannt\n")
add("привязан   %s\n", "linked     %s\n", "verknüpft  %s\n")
add("токен      ОТСУТСТВУЕТ — пройдите allan connect заново\n", "token      MISSING — run allan connect again\n", "Token      FEHLT — allan connect erneut ausführen\n")
add("токен      %s\n", "token      %s\n", "Token      %s\n")
add("Связать эту машину с KEYTRON Prime\n\n  1. Откройте в браузере:  %s/pair\n  2. Войдите на сайт (или зарегистрируйтесь)\n  3. Нажмите «Выдать код» и скопируйте код\n  4. Вставьте его сюда: /connect <код>\n\n",
    "Link this machine to KEYTRON Prime\n\n  1. Open in a browser:  %s/pair\n  2. Sign in to the site (or register)\n  3. Press “Issue code” and copy the code\n  4. Paste it here: /connect <code>\n\n",
    "Diese Maschine mit KEYTRON Prime verknüpfen\n\n  1. Im Browser öffnen:  %s/pair\n  2. Auf der Webseite anmelden (oder registrieren)\n  3. „Code ausstellen“ drücken und den Code kopieren\n  4. Hier einfügen: /connect <Code>\n\n")
add("Код со страницы: ", "Code from the page: ", "Code von der Seite: ")
add("лог пуст: ", "log is empty: ", "Log ist leer: ")
add("нет токена воркера", "no worker token", "kein Worker-Token")
add("из --token", "from --token", "aus --token")
add("из ALLAN_WORKER_TOKEN", "from ALLAN_WORKER_TOKEN", "aus ALLAN_WORKER_TOKEN")
add("из allan connect", "from allan connect", "aus allan connect")

def main():
    files = sorted(glob.glob("internal/tui/*.go")) + sorted(glob.glob("cmd/allan/*.go"))
    sources = {}
    for f in files:
        if f.endswith("_test.go"):
            continue
        src = open(f, encoding="utf-8").read()
        for m in re.finditer(r'"((?:[^"\\\n]|\\.)*[А-Яа-яЁё](?:[^"\\\n]|\\.)*)"', src):
            key = unescape(m.group(1))
            sources.setdefault(key, f)

    missing = [k for k in sources if k not in EN]
    extra = [k for k in EN if k not in sources]
    for k in missing:
        print("MISSING TRANSLATION:", sources[k], "|", repr(k), file=sys.stderr)
    for k in extra:
        print("UNUSED CATALOG ENTRY:", repr(k), file=sys.stderr)

    if missing:
        print(f"\n{len(missing)} untranslated string(s)", file=sys.stderr)
        return 1

    out = []
    out.append("// Code generated by internal/i18n/gen.py; edit the translations there.\n")
    out.append("package i18n\n")
    out.append("// messages holds every user-visible string, keyed by its Russian source text.")
    out.append("var messages = map[string]Msg{")
    for ru in sorted(EN):
        out.append("\t%s: {En: %s, De: %s}," % (go_string(ru), go_string(EN[ru]), go_string(DE[ru])))
    out.append("}\n")
    open("internal/i18n/catalog.go", "w", encoding="utf-8").write("\n".join(out))
    print(f"catalog.go written: {len(EN)} messages")
    return 0


if __name__ == "__main__":
    sys.exit(main())
