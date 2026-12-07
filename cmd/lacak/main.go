package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"lacak/internal/config"
	"lacak/internal/httpapi"
	"lacak/internal/repository"
	"lacak/internal/whatsapp"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || (args[0] != "migrate" && args[0] != "serve") {
		return fmt.Errorf("usage: lacak {migrate|serve}")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := repository.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("close database: %v", err)
		}
	}()
	if err := repository.Migrate(ctx, db); err != nil {
		return err
	}
	if args[0] == "migrate" {
		log.Print("migrations complete")
		return nil
	}

	keys, err := config.LoadAPIKeys()
	if err != nil {
		return fmt.Errorf("load API authentication: %w", err)
	}
	messages := repository.NewMessages(db)
	wa, err := whatsapp.Open(ctx, cfg.WASessionDBPath, messages)
	if err != nil {
		return err
	}
	defer func() {
		if err := wa.Close(); err != nil {
			log.Printf("close WhatsApp session database: %v", err)
		}
	}()
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(keys, wa, repository.NewGroups(db), messages),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen HTTP: %w", err)
	}
	log.Printf("server listening: environment=%s address=%s", cfg.Environment, listener.Addr())
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.Serve(listener)
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
		if err := <-serverErrors; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}
