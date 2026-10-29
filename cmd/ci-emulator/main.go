// Команда ci-emulator имитирует сервер непрерывной интеграции: генерирует
// отчёты о прогонах автотестов и отправляет их в GRATES, как настоящий CI.
//
// Пример: go run ./cmd/ci-emulator -builds 30 -platforms PC,PS5,XboxSeries,Switch
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"grates/internal/emulator"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

type options struct {
	url       string
	project   string
	branch    string
	builds    int
	start     int
	platforms []string
	config    string
	seed      uint64
	delay     time.Duration
}

func parseFlags(args []string) (options, error) {
	var o options
	var platforms string

	fs := flag.NewFlagSet("ci-emulator", flag.ContinueOnError)
	fs.StringVar(&o.url, "url", "http://localhost:8080", "адрес сервиса GRATES")
	fs.StringVar(&o.project, "project", "SpaceRacer", "проект (игра)")
	fs.StringVar(&o.branch, "branch", "main", "ветка")
	fs.IntVar(&o.builds, "builds", 30, "сколько сборок отправить")
	fs.IntVar(&o.start, "start", 1, "номер первой сборки")
	fs.StringVar(&platforms, "platforms", "PC,PS5,XboxSeries,Switch", "платформы через запятую")
	fs.StringVar(&o.config, "config", "Development", "конфигурация сборки")
	fs.Uint64Var(&o.seed, "seed", 42, "зерно генератора: одинаковый seed — одинаковые данные")
	fs.DurationVar(&o.delay, "delay", 0, "пауза между отчётами, например 200ms")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}

	for _, p := range strings.Split(platforms, ",") {
		if p = strings.TrimSpace(p); p != "" {
			o.platforms = append(o.platforms, p)
		}
	}
	switch {
	case o.builds < 1:
		return options{}, errors.New("-builds должно быть больше 0")
	case o.start < 1:
		return options{}, errors.New("-start должно быть больше 0")
	case len(o.platforms) == 0:
		return options{}, errors.New("-platforms: не задано ни одной платформы")
	}
	o.url = strings.TrimRight(o.url, "/")
	return o, nil
}

func run(ctx context.Context, args []string, out io.Writer) error {
	o, err := parseFlags(args)
	if err != nil {
		return err
	}

	gen := emulator.New(emulator.Options{Project: o.project, Branch: o.branch, Config: o.config, Seed: o.seed})
	client := newSender(o.url, &http.Client{Timeout: 30 * time.Second})

	var st stats
	for build := o.start; build < o.start+o.builds; build++ {
		for _, platform := range o.platforms {
			res, err := client.send(ctx, gen.Report(build, platform))
			if err != nil {
				// Сервис недоступен или пользователь нажал Ctrl+C — дальше слать бессмысленно.
				return err
			}
			st.add(res)
			fmt.Fprintf(out, "#%-4d %-11s %s\n", build, platform, res)

			if o.delay > 0 {
				select {
				case <-time.After(o.delay):
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
	}

	fmt.Fprintf(out, "\nОтправлено: %d · принято: %d · уже были: %d · ошибок: %d\n",
		st.sent, st.created, st.existed, st.failed)
	if st.failed > 0 {
		return fmt.Errorf("сервис отклонил отчётов: %d", st.failed)
	}
	return nil
}

type stats struct {
	sent, created, existed, failed int
}

func (s *stats) add(r sendResult) {
	s.sent++
	switch r.status {
	case http.StatusCreated:
		s.created++
	case http.StatusConflict:
		// Повторный запуск безопасен: прогон уже принят ранее.
		s.existed++
	default:
		s.failed++
	}
}
