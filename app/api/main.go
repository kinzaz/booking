package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"tickets/internal/telemetry"
	"time"

	"tickets/internal/booking"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var requestKey = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

func main() {
	environment := os.Getenv("APP_ENV")
	if environment == "" {
		environment = "local"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(
		"service", "tickets-api",
		"environment", environment,
		"version", version,
	)
	slog.SetDefault(logger)

	if err := run(environment); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(environment string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ttl := 15 * time.Minute
	if value := os.Getenv("BOOKING_TTL"); value != "" {
		var err error
		ttl, err = time.ParseDuration(value)
		if err != nil || ttl < time.Second || ttl > 24*time.Hour {
			return errors.New("BOOKING_TTL must be between 1s and 24h")
		}
	}
	db, err := booking.Open()
	if err != nil {
		return err
	}
	defer db.Close()

	migrateOnly := len(os.Args) == 2 && os.Args[1] == "migrate"
	if migrateOnly || os.Getenv("RUN_MIGRATIONS") != "false" {
		migration, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = booking.Migrate(migration, db, os.Getenv("SEED_DEMO") == "true")
		cancel()
		if err != nil {
			return err
		}
	}
	if migrateOnly {
		return nil
	}

	provider, err := telemetry.NewTracerProvider(ctx, environment, version)
	if err != nil {
		return err
	}
	otel.SetTracerProvider(provider)

	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := provider.Shutdown(flushCtx); err != nil {
			slog.Error("tracing shutdown failed", "error", err)
		}
	}()

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	maxInflight := 0
	if value := os.Getenv("API_MAX_INFLIGHT"); value != "" {
		maxInflight, err = strconv.Atoi(value)
		if err != nil || maxInflight < 0 || maxInflight > 1000 {
			return errors.New("API_MAX_INFLIGHT must be between 0 and 1000")
		}
	}
	server := &http.Server{
		Addr: addr, Handler: routes(db, ttl, maxInflight), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	slog.Info("api listening", "addr", addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

var version = "dev"

var httpRequests = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "tickets_http_requests_total",
		Help: "Total number of completed HTTP requests.",
	},
	[]string{"method", "route", "status"},
)

var httpRequestDuration = promauto.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "tickets_http_request_duration_seconds",
		Help:    "Duration of completed HTTP requests in seconds.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.3, 0.5, 1, 2.5, 5, 10}},
	[]string{"method", "route", "status"},
)

var apiOverloadRejected = promauto.NewCounter(prometheus.CounterOpts{
	Name: "tickets_api_overload_rejected_total",
	Help: "Booking requests rejected because the API concurrency limit was full.",
})

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (w *responseRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseRecorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func routes(db *sql.DB, ttl time.Duration, maxInflight int) http.Handler {
	mux := http.NewServeMux()
	bookingSlots := make(chan struct{}, maxInflight)
	limitBooking := func(next http.HandlerFunc) http.HandlerFunc {
		if maxInflight == 0 {
			return next
		}
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case bookingSlots <- struct{}{}:
				defer func() { <-bookingSlots }()
				next(w, r)
			default:
				apiOverloadRejected.Inc()
				jsonResponse(w, http.StatusServiceUnavailable, map[string]string{"error": "сервер занят, повторите запрос"})
			}
		}
	}

	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, http.StatusOK, map[string]string{"version": version})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			jsonResponse(w, 503, map[string]string{"error": "база недоступна"})
			return
		}
		jsonResponse(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		events, err := booking.Events(r.Context(), db)
		result(w, 200, events, err)
	})
	mux.HandleFunc("POST /api/bookings", limitBooking(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if !requestKey.MatchString(key) {
			result(w, 400, nil, errors.New("укажите ключ идемпотентности"))
			return
		}
		var input struct {
			EventID  string `json:"event_id"`
			Quantity int    `json:"quantity"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF ||
			strings.TrimSpace(input.EventID) == "" || len(input.EventID) > 128 || input.Quantity < 1 || input.Quantity > 8 {
			result(w, 400, nil, errors.New("укажите мероприятие и количество билетов от 1 до 8"))
			return
		}
		reservation, err := booking.Create(r.Context(), db, key, input.EventID, input.Quantity, ttl)
		result(w, 201, reservation, err)
	}))
	for method, action := range map[string]func(context.Context, *sql.DB, string) (booking.Reservation, error){
		"GET": booking.Get, "DELETE": booking.Cancel,
	} {
		handler := func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if !uuid.MatchString(id) {
				result(w, 400, nil, errors.New("некорректный номер брони"))
				return
			}
			reservation, err := action(r.Context(), db, id)
			result(w, 200, reservation, err)
		}
		mux.HandleFunc(method+" /api/bookings/{id}", handler)
	}

	tracer := otel.Tracer("tickets/api")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		requestID := r.Header.Get("X-Request-ID")
		if !requestKey.MatchString(requestID) {
			requestID = rand.Text()
		}
		w.Header().Set("X-Request-ID", requestID)
		recorder := &responseRecorder{ResponseWriter: w}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		spanCtx, span := tracer.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()

		request := r.WithContext(spanCtx)

		mux.ServeHTTP(recorder, request)

		duration := time.Since(started)

		route := request.Pattern
		if route == "" {
			route = "unmatched"
		}

		span.SetName(route)

		if recorder.status == 0 {
			recorder.status = http.StatusOK
		}

		if route != "GET /metrics" &&
			route != "GET /health" &&
			route != "GET /ready" {
			httpRequests.WithLabelValues(
				r.Method,
				route,
				strconv.Itoa(recorder.status),
			).Inc()

			httpRequestDuration.WithLabelValues(
				r.Method,
				route,
				strconv.Itoa(recorder.status),
			).Observe(duration.Seconds())
		}

		slog.Info("http request completed",
			"method", r.Method,
			"route", route,
			"request_id", requestID,
			"trace_id", span.SpanContext().TraceID().String(),
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", float64(duration.Microseconds())/1000)
	})
}

func result(w http.ResponseWriter, status int, data any, err error) {
	if err == nil {
		jsonResponse(w, status, data)
		return
	}
	message := err.Error()
	switch {
	case status == 400:
	case errors.Is(err, sql.ErrNoRows):
		status, message = 404, "запись не найдена"
	case errors.Is(err, booking.ErrUnavailable), errors.Is(err, booking.ErrKeyConflict):
		status = 409
	default:
		slog.Error("request failed", "error", err)
		status, message = 500, "ошибка сервера, попробуйте снова"
	}
	jsonResponse(w, status, map[string]string{"error": message})
}

func jsonResponse(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
