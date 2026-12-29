package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/keytron/allan/agent/internal/secrets"
)

type Config struct {
	// Secrets holds provider API keys. Keys are never written to config.toml:
	// Load fills APIKey fields from here and Save strips them.
	Secrets secrets.Store `toml:"-"`

	Agent     AgentConfig               `toml:"agent"`
	Backend   BackendConfig             `toml:"backend"`
	Providers map[string]ProviderConfig `toml:"providers"`
	TUI       TUIConfig                 `toml:"tui"`
	Memory    MemoryConfig              `toml:"memory"`
	Tools     ToolsConfig               `toml:"tools"`
	// Audio lists speech engines on this machine beyond the ones allan serve
	// finds by itself (whisper, Ollama ASR models, MLX TTS).
	Audio []AudioEngine `toml:"audio,omitempty"`
	// MCP — внешние MCP-серверы: их инструменты становятся инструментами агента
	// под именами mcp__<сервер>__<инструмент>. Ключ таблицы — имя сервера.
	MCP map[string]MCPServer `toml:"mcp,omitempty"`
	// Think — уровень размышлений по моделям: ключ "провайдер/модель",
	// значение off|low|medium|high|max. Нет записи — умолчание модели.
	Think map[string]string `toml:"think,omitempty"`
}

// ThinkFor — уровень размышлений для модели ("" — умолчание провайдера).
func (c *Config) ThinkFor(provider, model string) string {
	if c == nil {
		return ""
	}
	return c.Think[provider+"/"+model]
}

// MCPServer описывает один MCP-сервер: либо команду (stdio), либо адрес (HTTP).
// В значениях env и headers работают ссылки на переменные окружения: ${NAME}.
type MCPServer struct {
	Command string            `toml:"command,omitempty"`
	Args    []string          `toml:"args,omitempty"`
	Env     map[string]string `toml:"env,omitempty"`
	URL     string            `toml:"url,omitempty"`
	// Transport для URL: "http" (streamable HTTP, по умолчанию) или "sse" (старый).
	Transport string            `toml:"transport,omitempty"`
	Headers   map[string]string `toml:"headers,omitempty"`
	// Tools — если задан, агенту отдаются только эти инструменты сервера:
	// у некоторых серверов их десятки, и каждый съедает контекст модели.
	Tools    []string `toml:"tools,omitempty"`
	Disabled bool     `toml:"disabled,omitempty"`
	// Load — когда схемы инструментов сервера уходят модели:
	// "auto" (по умолчанию) — сразу, пока все такие серверы вместе легче
	// tools.mcp_auto_tokens, иначе по требованию через load_tools;
	// "always" — в каждом запросе; "deferred" — только по требованию.
	Load string `toml:"load,omitempty"`
	// Timeout вызова инструмента в секундах (по умолчанию 120).
	Timeout int `toml:"timeout,omitempty"`
}

// AudioEngine is a speech-to-text or text-to-speech command on this machine.
// Command placeholders: {input} audio file, {outdir} folder for results,
// {lang} ISO code (ru), {lang_name} English name (russian), {text}, {voice}.
// An argument that is only {lang} or {voice} is dropped together with the
// flag before it when the value is empty.
type AudioEngine struct {
	Name    string   `toml:"name"`
	Kind    string   `toml:"kind"` // stt | tts
	Command []string `toml:"command"`
	Voices  []string `toml:"voices,omitempty"`
}

type AgentConfig struct {
	Workspace                string  `toml:"workspace"`
	MaxToolCalls             int     `toml:"max_tool_calls"`
	ToolTimeout              int     `toml:"tool_timeout"`
	ScratchpadEnabled        bool    `toml:"scratchpad_enabled"`
	ScratchpadKeepLastResult int     `toml:"scratchpad_keep_last_results"`
	SkillMinToolCalls        int     `toml:"skill_min_tool_calls"`
	SkillSimilarityThreshold float64 `toml:"skill_similarity_threshold"`
	SkillEnabled             bool    `toml:"skill_enabled"`
	// SkillCooldown is the minimum pause between two saved skills, in seconds.
	SkillCooldown int `toml:"skill_cooldown"`
}

type BackendConfig struct {
	Type    string `toml:"type"`
	Model   string `toml:"model"`
	BaseURL string `toml:"base_url"`
	APIKey  string `toml:"api_key,omitempty"`
}

type ProviderConfig struct {
	Type    string `toml:"type"`
	BaseURL string `toml:"base_url"`
	APIKey  string `toml:"api_key,omitempty"`
}

type TUIConfig struct {
	Theme          string `toml:"theme"`
	ShowTimestamps bool   `toml:"show_timestamps"`
	// Lang is the interface language: ru, en or de; empty follows the environment.
	Lang          string `toml:"lang"`
	VoiceEnabled  bool   `toml:"voice_enabled"`
	VoiceAutoSend bool   `toml:"voice_auto_send"`
	VoiceTTS      bool   `toml:"voice_tts"`
	VoiceSTTModel string `toml:"voice_stt_model,omitempty"`
	VoiceTTSModel string `toml:"voice_tts_model,omitempty"`
	VoiceTTSVoice string `toml:"voice_tts_voice,omitempty"`
	// VoiceLang — язык речи для распознавания и озвучки (ru, en, de, …; "auto" —
	// модель определяет сама). Пусто — по локали системы, не по языку интерфейса.
	VoiceLang string `toml:"voice_lang,omitempty"`
}

type MemoryConfig struct {
	Enabled                  bool   `toml:"enabled"`
	DBPath                   string `toml:"db_path"`
	ChromaDBURL              string `toml:"chromadb_url"`
	ChromaDBCollectionPrefix string `toml:"chromadb_collection_prefix"`
	MemorySummarizeEvery     int    `toml:"memory_summarize_every"`
}

type ToolsConfig struct {
	Shell ShellToolConfig `toml:"shell"`
	SSH   SSHToolConfig   `toml:"ssh"`
	// Morph — опциональная интеграция со спецмоделями MorphLLM (Fast Apply, Compact).
	Morph MorphToolConfig `toml:"morph,omitempty"`
	// MCPAutoTokens — порог для MCP-серверов с load = "auto": если их схемы
	// вместе тяжелее (оценка в токенах), модель видит только каталог и
	// подгружает нужное сама. 0 — 4000, -1 — всегда показывать всё.
	MCPAutoTokens int `toml:"mcp_auto_tokens,omitempty"`
	// Web — веб-поиск через шлюз KEYTRON Prime: инструмент web_search и /web.
	Web WebConfig `toml:"web,omitempty"`
}

// DefaultWebEngine is the self-hosted SearXNG of the gateway: it costs
// nothing, unlike Brave, which bills per request after the free credit.
const DefaultWebEngine = "searxng"

// DefaultWebLimit is how many results one search returns.
const DefaultWebLimit = 5

// WebConfig configures the web_search tool and the /web command. Search goes
// through the KEYTRON Prime gateway, so it needs a keytron key.
type WebConfig struct {
	// Disabled turns the automatic tool off; an explicit "/web <query>" still
	// searches. Off means on, so a missing section keeps the default.
	Disabled bool `toml:"disabled,omitempty"`
	// Engine is the default engine: searxng (own server, free), brave, both,
	// ygg, all or auto. The free engines can still be picked per call.
	Engine string `toml:"engine,omitempty"`
	// Limit is the number of results one search returns (1..20).
	Limit int `toml:"limit,omitempty"`
}

// MorphToolConfig toggles optional MorphLLM specialized helpers (off by default).
type MorphToolConfig struct {
	// FastApply registers the fast_apply tool when a morph API key is available.
	FastApply bool `toml:"fast_apply,omitempty"`
	// Compact routes /compact through Morph's /v1/compact (morph-compactor) when available.
	Compact bool `toml:"compact,omitempty"`
	// ApplyModel overrides the Fast Apply model (default "morph-v3-fast").
	ApplyModel string `toml:"apply_model,omitempty"`
}

type ShellToolConfig struct {
	Default                string   `toml:"default"`
	PTYEnabled             bool     `toml:"pty_enabled"`
	PTYFocusKey            string   `toml:"pty_focus_key"`
	PTYAutoFocusOnInput    bool     `toml:"pty_auto_focus_on_input"`
	PTYInteractivePatterns []string `toml:"pty_interactive_patterns"`
}

type SSHToolConfig struct {
	Enabled          bool `toml:"enabled"`
	KnownHostsStrict bool `toml:"known_hosts_strict"`
	DefaultTimeout   int  `toml:"default_timeout"`
}

// DefaultMaxToolCalls is the per-request tool-call limit. Configs written
// before 0.4.10 carry the old default of 10, which a single web search used up;
// Load raises that value to the new default.
const (
	DefaultMaxToolCalls = 50
	oldMaxToolCalls     = 10
)

func Default() *Config {
	return &Config{
		Agent: AgentConfig{
			Workspace:                ".",
			MaxToolCalls:             DefaultMaxToolCalls,
			ToolTimeout:              30,
			ScratchpadEnabled:        true,
			ScratchpadKeepLastResult: 2,
			SkillMinToolCalls:        3,
			SkillSimilarityThreshold: 0.75,
			SkillEnabled:             true,
			SkillCooldown:            300,
		},
		Backend: BackendConfig{
			Type:  "ollama",
			Model: "llama3.2",
		},
		Providers: map[string]ProviderConfig{},
		TUI: TUIConfig{
			Theme:          "dark",
			ShowTimestamps: false,
			Lang:           "", // пусто — язык из окружения (LANG), иначе английский
			VoiceEnabled:   true,
			VoiceAutoSend:  false,
			VoiceTTS:       true,
		},
		Memory: MemoryConfig{
			Enabled:                  true,
			DBPath:                   "~/.allan/memory.db",
			ChromaDBURL:              "http://localhost:8000",
			ChromaDBCollectionPrefix: "allan",
			MemorySummarizeEvery:     20,
		},
		Tools: ToolsConfig{
			Shell: ShellToolConfig{
				Default:             "bash",
				PTYEnabled:          true,
				PTYFocusKey:         "tab",
				PTYAutoFocusOnInput: true,
				PTYInteractivePatterns: []string{
					"password", "Password", "пароль",
					"(yes/no)", "Passphrase", "[Y/n]", "[y/N]",
				},
			},
			SSH: SSHToolConfig{
				Enabled:          true,
				KnownHostsStrict: true,
				DefaultTimeout:   30,
			},
			Web: WebConfig{
				Engine: DefaultWebEngine,
				Limit:  DefaultWebLimit,
			},
		},
	}
}

func ConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".allan"), nil
}

func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// OpenSecrets exposes the secret store for callers outside the config package
// (the pairing flow keeps the worker token there).
func OpenSecrets(dir string) secrets.Store {
	return secrets.Open(dir)
}

func Expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// LangFromFile reads only the interface language from config.toml, without
// touching the secret store: the CLI needs it before anything else is parsed.
func LangFromFile() string {
	path, err := ConfigPath()
	if err != nil {
		return ""
	}
	var probe struct {
		TUI struct {
			Lang string `toml:"lang"`
		} `toml:"tui"`
	}
	if _, err := toml.DecodeFile(path, &probe); err != nil {
		return ""
	}
	return probe.TUI.Lang
}

func Load() (*Config, bool, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false, err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		cfg := Default()
		cfg.Secrets = secrets.Open(dir)
		if err := Save(cfg); err != nil {
			return nil, false, err
		}
		return cfg, true, nil
	}
	cfg := Default()
	if _, err := toml.DecodeFile(path, cfg); err != nil {
		return nil, false, fmt.Errorf("failed to decode config: %w", err)
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]ProviderConfig{}
	}
	cfg.Secrets = secrets.Open(dir)
	if err := cfg.loadSecrets(); err != nil {
		return nil, false, err
	}
	if cfg.Agent.MaxToolCalls == oldMaxToolCalls {
		cfg.Agent.MaxToolCalls = DefaultMaxToolCalls
		if err := Save(cfg); err != nil {
			return nil, false, err
		}
	}
	return cfg, false, nil
}

// loadSecrets moves any plaintext api_key left in config.toml (older
// versions stored them there) into the secret store, then fills APIKey
// fields from the store for the running process.
func (c *Config) loadSecrets() error {
	migrated := false
	for name, p := range c.Providers {
		if p.APIKey != "" {
			if err := c.Secrets.Set(name, p.APIKey); err != nil {
				return fmt.Errorf("move %s key to %s: %w", name, c.Secrets.Kind(), err)
			}
			migrated = true
			continue
		}
		key, err := c.Secrets.Get(name)
		if err != nil && err != secrets.ErrNotFound {
			return fmt.Errorf("read %s key from %s: %w", name, c.Secrets.Kind(), err)
		}
		p.APIKey = key
		c.Providers[name] = p
	}
	c.addKeytron()
	if c.Backend.APIKey != "" {
		if _, ok := c.Providers[c.Backend.Type]; !ok {
			if err := c.Secrets.Set(c.Backend.Type, c.Backend.APIKey); err != nil {
				return err
			}
		}
		migrated = true
	} else if p, ok := c.Providers[c.Backend.Type]; ok {
		c.Backend.APIKey = p.APIKey
	} else if key, err := c.Secrets.Get(c.Backend.Type); err == nil {
		c.Backend.APIKey = key
	}
	if migrated {
		return Save(c)
	}
	return nil
}

// KeytronGateway is the KEYTRON Prime OpenAI-compatible gateway.
const KeytronGateway = "https://keytron-prime.org/api/ai/v1"

// pairingTokenName is where `allan connect` keeps the worker token (link.TokenName).
const pairingTokenName = "keytron-worker"

// addKeytron makes the site's gateway available as the "keytron" provider as
// soon as the machine is paired: the site accepts the worker token as a
// gateway key for the same account, so no separate kp-… key is needed. An
// explicit `allan key set keytron` still wins.
func (c *Config) addKeytron() {
	p, ok := c.Providers["keytron"]
	if ok && p.APIKey != "" {
		return
	}
	token, err := c.Secrets.Get(pairingTokenName)
	if err != nil || token == "" {
		return
	}
	if p.Type == "" {
		p.Type = "openai"
	}
	if p.BaseURL == "" {
		p.BaseURL = KeytronGateway
	}
	p.APIKey = token
	c.Providers["keytron"] = p
}

func Save(cfg *Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	// Load creates the directory; a Save that comes first (tests, tools built
	// on the config) must not fail for lack of it.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Encode a copy without keys: secrets live only in cfg.Secrets.
	out := *cfg
	out.Backend.APIKey = ""
	out.Providers = make(map[string]ProviderConfig, len(cfg.Providers))
	for name, p := range cfg.Providers {
		p.APIKey = ""
		out.Providers[name] = p
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(&out); err != nil {
		return err
	}
	return secrets.WriteFileAtomic(path, buf.Bytes(), 0o600)
}
