# Allan roadmap

Stage: 0.4.15

Stages go in order: `[x]` is done, `[ ]` is planned. The current stage is the first unfinished one.

## Agent core
- [x] ReAct loop with tool calls
- [x] Tools: shell with destructive-command checks, file read/write, web search, SSH
- [x] PTY mode: interactive commands and `sudo` inside the agent
- [x] Scratchpad compression in long sessions

## Terminal interface
- [x] Bubbletea TUI: slash commands with autocompletion, input history
- [x] Tool calls rendered as separate blocks with status
- [x] Session summary on exit
- [x] Reworked UI: single background, welcome card, framed input, spinner, Markdown replies, collapsed tool output, mouse-wheel scrolling, Russian `allan --help`
- [x] Keyboard navigation: model and provider pickers (arrows, search, Enter), Enter runs the highlighted suggestion, Esc stops the agent, double Ctrl+C to quit

## Memory and skills
- [x] SQLite memory: sessions, conversations, facts with full-text search, `--resume`
- [x] Semantic memory in ChromaDB
- [x] Skill Engine: successful solutions are saved as skills and reused

## Models
- [x] Anthropic, OpenAI, Ollama, llama.cpp and LM Studio backends
- [x] Automatic selection of an available local backend
- [x] Provider keys right from the TUI (`/api`) and picking a model from a catalog in `/model`
- [x] Grok (xAI) as a provider
- [x] Cloud providers: OpenRouter, OpenCode Zen, Ollama Cloud (API key, separate from local Ollama), Hugging Face Inference Providers, Featherless.ai, Z.ai; since 0.4.11 also NVIDIA (build.nvidia.com), Mistral, Google Gemini, Perplexity, Liquid AI
- [x] Keys in the system keyring (0600 file fallback), custom endpoints, `allan key` with hidden input
- [x] GigaChat (Sber): OAuth with the authorization key, bundled Russian Trusted Root CA, function calling
- [x] Model caption under replies, `/compact` to summarize history
- [x] Interface languages: ru (source), en, de — `/lang`, `--lang`, `tui.lang` in the config
- [x] `allan serve`: headless HTTP/SSE worker for the phone app and the site, token auth, per-client sessions
- [x] `allan connect` and `/connect`: pair the machine with KEYTRON Prime (one-time code from the site, token in the keyring)
- [x] `--resume [id]` really resumes: history is loaded and shown; a specific session id can be given
- [x] Retry instead of retyping: after `/model` an interrupted request repeats on the new model (`/retry` too)
- [x] Skill Engine no longer saves skills for greetings and one-tool turns (cooldown, duplicate check, `skill_enabled`)
- [x] MCP support: connect MCP servers (stdio and HTTP) as agent tools; schemas load on demand (`load_tools`) so they do not eat the context
- [ ] Test the agent on free models (OpenRouter free, Ollama Cloud Free): tool calls, long sessions
- [x] Several PCs per account: stable `machine_id` (`allan id`, shown in `--help`), name and worker address at `allan connect`, a PC picker in the app; workers isolated between users
- [x] Secrets fallback: when the keyring refuses (macOS over SSH) the token goes to `~/.allan/secrets.json` (0600)
- [x] WARP packages: `allan` 0.4.0 for linux-x86_64, linux-aarch64, android-aarch64 (Termux) and macos-aarch64; `go` 1.27.1 for Termux
- [x] Reverse tunnel (0.4.1): `allan serve` keeps an outbound WebSocket to the site, so the phone and the site reach a PC behind NAT without Tailscale
- [x] `keytron` provider (0.4.1): the site's own models and the user's BYOK keys through one `kp-…` key, spending shown on the site
- [x] 0.4.2: `allan serve` goes to the background from a terminal (`status`, `logs`, `stop`, `--foreground`); the site lists the PC's own models (`/v1/llm` proxy) in its chat; `keytron` appears by itself after `allan connect`; the language follows the environment, English when it says nothing
- [x] 0.4.3: speech on the PC for the site: `/v1/audio` finds whisper, Ollama ASR models and MLX TTS by itself (plus `[[audio]]` commands), transcribes and speaks in the OpenRouter JSON shape
- [x] 0.4.4: `allan audio [setup]`: macOS `say` and on-device Apple dictation (helper app), faster-whisper and Piper installed without root
- [x] 0.4.5–0.4.8: model list grouped by where it runs (site, PC, BYOK), `/usage` with balances, balance under the input, ←/→ through providers and computers in `/model`, translated status line, cloud providers without a key flagged
- [x] 0.4.9: OpenRouter sign-in in the browser (`allan key login openrouter`)
- [x] 0.4.10: tool-call limit 50 (old configs with 10 are raised), history survives hitting the limit, Allan-LM credited as commit co-author
- [x] 0.4.11: NVIDIA, Mistral, Gemini, Perplexity and Liquid AI providers; embeddings, rerankers and safety classifiers are kept out of `/model`; golang.org/x/crypto 0.59.0
- [x] 0.4.12: MCP client (`allan mcp`, `/mcp`, on-demand `load_tools`); voice in the TUI: hold Space to dictate, Ctrl+G, spoken replies, a spectrum dock, STT/TTS through KEYTRON BYOK, own PCs and local engines with automatic fallback; speech language from the system locale (no voice input in Termux)
- [x] 0.4.13: `/mcp` panel (toggle, reconnect, load mode, remove — one server at a time, no restart); `/think` reasoning effort per model (OpenRouter, OpenAI-compatible, Anthropic) with a silent retry when unsupported; reasoning shown above replies
- [x] 0.4.14: `allan serve` drops the code fences models put around `<file>` blocks in `/v1/llm/<provider>/chat/completions` (streamed and plain JSON), so the site stops leaving an empty code block after cutting the file into an attachment; ordinary code blocks are left alone
- [x] 0.4.15: replies are printed as the model writes them (streaming for OpenAI-compatible and Anthropic backends, with tool calls and usage parsed from the stream); typing is never blocked while the agent works: `Enter` is a correction (at once after a tool) or goes to the queue, `Alt+Enter`/`/now` cuts the agent off, `Esc` stops it and the unfinished reply stays on screen and in the history; the input is free right after the answer; `web_search` through the KEYTRON Prime gateway and the `/web` command (replacing the DuckDuckGo stub); provider errors read as one line; tool calls with non-JSON arguments are reported back instead of run empty; message queue, steering, overlays, `/usage`, Morph provider and `fast_apply`, dynamic MCP and the interactive `/resume` from the Dec 26 work; TUI tests no longer touch `~/.allan/config.toml`
- [ ] Per-user API keys on the worker, so a site user can bring their own model access

## Quality and releases
- [ ] CI: build and tests on every push
- [x] Prebuilt binaries in GitHub releases

## Next: every Allan on one account together (plan for 2026-10-03)
- [ ] Reverse channel: the worker dials the site over `wss://` with its token and the site relays requests through that connection. Works behind NAT, needs no Tailscale or open ports, suits ordinary users
- [ ] Mesh through the account: install and sign in Allan on one PC, then the same on a second one; from the second, use the first one's models and keys and work where you sit (like Tailscale in spirit, but on top of the KEYTRON Prime account)
- [ ] A direct Tailscale address stays as an optional fast path for your own machines
- [ ] Mac agent tools: OCR (Vision), speech-to-text from a file (Speech), `say`; the Mac GUI via RustDesk (AnyDesk as a backup)
- [ ] `allan serve --tailscale` flag (listen on the Tailscale address without typing the IP)
