package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/i18n"
	"github.com/keytron/allan/agent/internal/link"
)

const connectUsage = `allan connect — связать эту машину с KEYTRON Prime

  allan connect              показать страницу и принять код оттуда
  allan connect <код>        сразу обменять код на токен (для скриптов)
  allan connect status       что сейчас подключено
  allan connect url          только ссылка на страницу привязки
  allan connect reset        забыть сервер и удалить токен

Флаги:
  --server <url>    адрес KEYTRON Prime (по умолчанию %s, или ALLAN_SERVER_URL)
  --name <имя>      как подписать этот ПК в приложении (по умолчанию имя хоста)
  --address <url>   где сайт достучится до воркера (по умолчанию Tailscale-адрес
                    этой машины и порт 8790)

Как это работает: страница выдаёт одноразовый код после входа на сайт,
эта команда обменивает код на общий токен и кладёт его в системный keyring.
Дальше телефон и сайт обращаются к агенту через сервер с этим токеном.
`

func runConnect(args []string) int {
	var serverURL, name, address string
	var positional []string
	takeOpt := func(flagName string, i *int) (string, bool) {
		if v, ok := strings.CutPrefix(args[*i], flagName+"="); ok {
			return v, true
		}
		if args[*i] == flagName {
			if *i+1 >= len(args) {
				fmt.Fprint(os.Stderr, i18n.F("флаг %s требует значение\n", flagName))
				return "", false
			}
			*i++
			return args[*i], true
		}
		return "", false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--server" || strings.HasPrefix(a, "--server="):
			v, ok := takeOpt("--server", &i)
			if !ok {
				return 2
			}
			serverURL = v
		case a == "--name" || strings.HasPrefix(a, "--name="):
			v, ok := takeOpt("--name", &i)
			if !ok {
				return 2
			}
			name = v
		case a == "--address" || strings.HasPrefix(a, "--address="):
			v, ok := takeOpt("--address", &i)
			if !ok {
				return 2
			}
			address = v
		case a == "-h" || a == "--help" || a == "help":
			fmt.Print(i18n.F(connectUsage, link.DefaultServer))
			return 0
		case strings.HasPrefix(a, "-"):
			fmt.Fprint(os.Stderr, i18n.F("неизвестный флаг: %s\n", a))
			fmt.Fprint(os.Stderr, i18n.F(connectUsage, link.DefaultServer))
			return 2
		default:
			positional = append(positional, a)
		}
	}

	sub, code := "pair", ""
	if len(positional) > 0 {
		sub = strings.ToLower(positional[0])
	}
	if len(positional) > 1 {
		code = positional[1]
	}

	switch sub {
	case "url":
		fmt.Println(link.ServerURL(serverURL))
		return 0
	case "status":
		st, token, err := link.Load()
		if err != nil {
			fmt.Println(link.Summary(nil, ""))
			fmt.Println(i18n.S("Запустите: allan connect"))
			return 1
		}
		fmt.Println(link.Summary(st, token))
		if token == "" {
			return 1
		}
		fmt.Println()
		fmt.Println(i18n.S("Запустить воркер:  allan serve"))
		return 0
	case "reset", "forget":
		st, _, _ := link.Load()
		if err := link.Reset(); err != nil {
			fmt.Fprint(os.Stderr, i18n.F("не удалось сбросить: %v\n", err))
			return 1
		}
		if st != nil {
			fmt.Print(i18n.F("Связь с %s удалена, токен воркера стёрт.\n", st.Server))
		} else {
			fmt.Println(i18n.S("Нечего сбрасывать."))
		}
		return 0
	case "pair", "start":
		return connectPair(serverURL, code, name, address)
	default:
		// `allan connect <код>` without a subcommand
		return connectPair(serverURL, sub, name, address)
	}
}

func connectPair(serverURL, code, name, address string) int {
	base := link.ServerURL(serverURL)
	if strings.TrimSpace(code) == "" {
		fmt.Print(link.Instructions(base))
		fmt.Print(i18n.S("Код со страницы: "))
		line, err := readLine()
		fmt.Println()
		if err != nil {
			fmt.Fprint(os.Stderr, i18n.F("ввод кода: %v\n", err))
			return 1
		}
		code = strings.TrimSpace(line)
	}
	if code == "" {
		fmt.Fprintln(os.Stderr, i18n.S("пустой код, ничего не подключено"))
		return 1
	}

	if strings.TrimSpace(name) == "" {
		name = link.MachineName()
	}
	if strings.TrimSpace(address) == "" {
		address = link.TailscaleAddress("")
	}
	meta := link.Meta{
		Version:   version,
		MachineID: link.MachineID(),
		Name:      strings.TrimSpace(name),
		Address:   strings.TrimSpace(address),
	}
	st, token, err := link.Exchange(context.Background(), base, code, meta)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.F("не получилось обменять код: %v\n", err))
		fmt.Fprint(os.Stderr, i18n.F("Проверьте, что код ещё действителен и вы вошли на %s\n", base))
		return 1
	}
	if err := link.Save(st, token); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	fmt.Println()
	fmt.Print(i18n.F("Машина связана с %s\n", st.Server))
	if st.Name != "" {
		fmt.Print(i18n.F("  имя       %s\n", st.Name))
	}
	if st.WorkerID != "" {
		fmt.Printf("  worker id %s\n", st.WorkerID)
	}
	fmt.Print(i18n.F("  id машины %s\n", meta.MachineID))
	if meta.Address != "" {
		fmt.Print(i18n.F("  адрес     %s (по нему сайт достучится до воркера)\n", meta.Address))
	} else {
		fmt.Println(i18n.S("  адрес     не найден (нет Tailscale): укажите --address http://<ip>:8790"))
	}
	fmt.Print(i18n.F("  токен     %s (в системном keyring)\n", link.MaskToken(token)))
	fmt.Println()
	fmt.Println(i18n.S("Теперь запустите воркер, чтобы телефон и сайт до него достучались:"))
	fmt.Println("  allan serve")
	return 0
}

func readLine() (string, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// runID prints what identifies this computer: the name shown in the app, the
// stable id, the address the site would use and the pairing status.
func runID() int {
	id := link.MachineID()
	fmt.Println(i18n.S("Эта машина"))
	fmt.Print(i18n.F("  имя        %s\n", link.MachineName()))
	fmt.Print(i18n.F("  id         %s\n", id))
	fmt.Print(i18n.F("  система    %s\n", hostPlatform()))
	if addr := link.TailscaleAddress(""); addr != "" {
		fmt.Print(i18n.F("  адрес      %s (Tailscale)\n", addr))
	} else {
		fmt.Println(i18n.S("  адрес      Tailscale не найден"))
	}
	st, token, err := link.Load()
	if err != nil || token == "" {
		fmt.Println(i18n.S("  привязка   нет — allan connect"))
	} else {
		fmt.Print(i18n.F("  привязка   %s как «%s»\n", st.Server, st.Name))
	}
	fmt.Println()
	fmt.Println(i18n.F("id хранится в %s и не меняется при обновлении и повторной привязке.", filepath.Join(configDirOrDot(), "machine_id")))
	return 0
}

func hostPlatform() string { return runtime.GOOS + "/" + runtime.GOARCH }

func configDirOrDot() string {
	if dir, err := config.ConfigDir(); err == nil {
		return dir
	}
	return ".allan"
}
