// Command api is the composition root: config -> db -> repo -> use case -> handler -> server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embed the zone database so ?tz= works in minimal containers

	apphttp "roombooking/internal/adapter/http"
	"roombooking/internal/adapter/repository/gormrepo"
	"roombooking/internal/adapter/web"
	"roombooking/internal/infrastructure/config"
	"roombooking/internal/infrastructure/database"
	"roombooking/internal/infrastructure/server"
	"roombooking/internal/usecase/booking"
	"roombooking/internal/usecase/room"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := database.Open(database.Config{
		Driver:          cfg.DBDriver,
		DSN:             cfg.DBDSN,
		MaxOpenConns:    cfg.DBMaxOpenConns,
		MaxIdleConns:    cfg.DBMaxIdleConns,
		ConnMaxLifetime: cfg.DBConnMaxLifetime,
	})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if cfg.AutoMigrate {
		if err := gormrepo.Migrate(db); err != nil {
			return err
		}
	}

	roomUC := room.NewService(gormrepo.NewRoomRepo(db))
	bookingUC := booking.NewService(gormrepo.NewBookingRepo(db), time.Now, cfg.MaxAdvance)
	app, err := server.New(log,
		server.Options{
			ReadTimeout:    cfg.HTTPReadTimeout,
			WriteTimeout:   cfg.HTTPWriteTimeout,
			IdleTimeout:    cfg.HTTPIdleTimeout,
			BodyLimit:      cfg.HTTPBodyLimit,
			RequestTimeout: cfg.RequestTimeout,
		},
		web.NewHandler(),
		apphttp.NewHealthHandler(sqlDB, cfg.HealthTimeout, log),
		apphttp.NewRoomHandler(roomUC),
		apphttp.NewBookingHandler(bookingUC, cfg.DefaultTZ),
	)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr, "db", cfg.DBDriver)
		errCh <- app.Listen(cfg.HTTPAddr)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := app.ShutdownWithContext(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
