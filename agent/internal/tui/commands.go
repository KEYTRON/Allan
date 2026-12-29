package tui

import (
	"fmt"

	"github.com/keytron/allan/agent/internal/i18n"
	"strings"
)

type SlashCommand struct {
	Name   string
	Help   string
	Insert string
}

var SlashCommands = []SlashCommand{
	{Name: "/model", Help: "Выбрать модель из списка (↑↓, поиск, Enter) или /model <provider/model>"},
	{Name: "/usage", Help: "Расход: эта сессия, контекст, сегодня, месяц, год и балансы"},
	{Name: "/compact", Help: "Сжать историю в сводку, чтобы экономить контекст и токены"},
	{Name: "/think", Help: "Уровень размышлений модели: off, low, medium, high, max (/think show — последние рассуждения)"},
	{Name: "/web", Help: "Поиск в интернете: /web <запрос>, /web engine <searxng|brave|both|ygg|all|auto>, on/off, limit"},
	{Name: "/mcp", Help: "MCP-серверы: управление, /mcp list, /mcp reload, /mcp add"},
	{Name: "/memory", Help: "Память и факты: /memory [facts|add|search|del]"},
	{Name: "/resume", Help: "Продолжить сессию: /resume [id] (без аргументов — список последних)"},
	{Name: "/inspect", Help: "Развернуть/свернуть рассуждения, вызовы инструментов и сводки /compact (Ctrl+E / Ctrl+O)"},
	{Name: "/lang", Help: "Язык интерфейса: ru, en, de (без аргументов — выбор)"},
	{Name: "/help", Help: "Список команд"},
	{Name: "/voice", Help: "Голосовой ввод/вывод и визуализатор: /voice [on|off|tts|auto|stt|record|test|stop]"},
	{Name: "/api", Help: "API-ключи и эндпоинты: /api add|key|endpoint|list|use|remove|refresh"},
	{Name: "/backend", Help: "Выбрать провайдера, затем его модель"},
	{Name: "/connect", Help: "Связать машину с KEYTRON Prime: /connect <код> (страница выдаёт код)"},
	{Name: "/tools", Help: "Список доступных тулз"},
	{Name: "/plan", Help: "Текущий план агента (scratchpad)"},
	{Name: "/skills", Help: "Список навыков (или show/delete/export)"},
	{Name: "/queue", Help: "Очередь сообщений: показать или /queue clear"},
	{Name: "/clear", Help: "Очистить историю"},
	{Name: "/config", Help: "Показать текущий конфиг"},
	{Name: "/quit", Help: "Выход"},
	{Name: "/exit", Help: "Выход"},
}

func MatchSlash(prefix string) []SlashCommand {
	var out []SlashCommand
	for _, c := range SlashCommands {
		if strings.HasPrefix(c.Name, prefix) {
			c.Insert = c.Name + " "
			out = append(out, c)
		}
	}
	return out
}

// helpText is the /help output: commands, then keys.
func helpText() string {
	var sb strings.Builder
	sb.WriteString(i18n.S("Команды\n"))
	for _, c := range SlashCommands {
		if c.Name == "/exit" {
			continue
		}
		sb.WriteString(fmt.Sprintf("  %-10s %s\n", c.Name, i18n.S(c.Help)))
	}
	sb.WriteString(i18n.S("\nКлавиши\n"))
	for _, k := range [][2]string{
		{"Enter", "отправить; пока агент работает — уточнение (после инструмента) или в очередь; в подсказке — выполнить команду"},
		{"Alt+Enter", "перебить агента новым сообщением: недописанный ответ остаётся (или /now <текст>)"},
		{"Ctrl+O", "развернуть или свернуть все рассуждения, вызовы инструментов и /compact"},
		{"Ctrl+E", "выбрать конкретный блок рассуждений или инструмента для разворачивания"},
		{"Пробел", "зажать — голосовой ввод (Push-to-Talk, в непустом поле допишет); на пустом вводе нажать — запись с автостопом"},
		{"Ctrl+G", "голосовой ввод в любой момент (дописать голосом к тексту)"},
		{"Tab", "дополнить команду; при запущенном shell — переключить фокус"},
		{"↑ ↓", "выбор в подсказке или списке; на пустом вводе — править очередь или история ввода"},
		{"Esc", "закрыть подсказку или список; пока агент работает — остановить его, написанное остаётся"},
		{"PgUp PgDn", "прокрутка, колесо мыши тоже работает"},
		{"Shift+мышь", "выделить и скопировать текст"},
		{"Ctrl+C", "очистить ввод; дважды на пустом вводе — выход"},
	} {
		sb.WriteString(fmt.Sprintf("  %-10s %s\n", k[0], i18n.S(k[1])))
	}
	sb.WriteString(i18n.S("\nВне TUI: allan key set <provider>, allan connect, allan serve. Справка: allan --help"))
	return sb.String()
}
