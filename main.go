package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	// Загружаем конфигурацию
	config := LoadConfig()

	// Создаем прокси
	proxy := NewProxy(config)

	// Настраиваем маршруты
	mux := proxy.SetupRoutes()

	// Создаем HTTP сервер
	server := &http.Server{
		Addr:         ":" + config.Port,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Канал для сигналов завершения
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	// Запускаем сервер в горутине
	go func() {
		log.Printf("Starting OpenAI proxy server on port %s", config.Port)
		log.Printf("OpenAI Base URL: %s", config.OpenAIBaseURL)
		log.Printf("Default model: %s", config.DefaultModel)

		if len(config.ModelMapping) > 0 {
			log.Printf("Model mappings:")
			for from, to := range config.ModelMapping {
				log.Printf("  %s -> %s", from, to)
			}
		}

		if config.WBConfig.Enabled {
			log.Printf("Wildberries API proxy enabled")
			log.Printf("WB Cache TTL: %d hours", config.WBConfig.CacheTTL)
			log.Printf("WB Cache clear interval: %d hours", config.WBConfig.CacheClearHours)
			log.Printf("WB Retry attempts: %d", config.WBConfig.RetryAttempts)
			log.Printf("WB API endpoints:")
			log.Printf("  /seller-analytics/* -> seller-analytics-api.wildberries.ru/*")
			log.Printf("  /advert/* -> advert-api.wildberries.ru/*")
		}

		log.Printf("Health check available at: http://localhost:%s/health", config.Port)

		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Error starting server: %v", err)
		}
	}()

	// Ждем сигнала завершения
	<-stop
	log.Println("Shutting down server...")

	// Graceful shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Error during server shutdown: %v", err)
	}

	log.Println("Server stopped")
}
