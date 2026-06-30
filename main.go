package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

type AnalysisRequest struct {
	FEN   string `json:"fen" binding:"required"`
	Depth int    `json:"depth" binding:"required,min=1,max=10"`
}

type AnalysisResponse struct {
	BestMove string `json:"bestMove"`
	Message  string `json:"message,omitempty"`
}

type EngineWrapper struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	mutex  sync.Mutex
	currentType string
}

func (e *EngineWrapper) SwitchEngineMode(mode string) error {
    e.mutex.Lock()
    defer e.mutex.Unlock()


    if e.currentType == mode {
        return nil
    }


    if e.cmd == nil || e.cmd.Process == nil || e.stdin == nil {
        return fmt.Errorf("engine is not currently running")
    }

  
    var command string
    if mode == "nnue" {
        command = "setoption name EngineType value nnue\n"
    } else {
        command = "setoption name EngineType value pst\n"
    }


    _, err := fmt.Fprint(e.stdin, command)
    if err != nil {
        return fmt.Errorf("failed to send switch command to engine: %w", err)
    }


    e.currentType = mode
    
    fmt.Printf("Go Wrapper: Sent dynamic switch command to C++ engine -> %s", command)
    return nil
}

type ConfigRequest struct {
    EngineType string `json:"engineType"`
}

var engine *EngineWrapper

func StartEngine(path string) {
	cmd := exec.Command(path, "--nnue")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()

	if err := cmd.Start(); err != nil {
		log.Fatalf("Failed to start engine: %v", err)
	}

	engine = &EngineWrapper{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
	}
	fmt.Println("C++ Engine started and persistent.")
}

func handleEngineSwitch(c *gin.Context) {
    var req ConfigRequest
    if err := c.ShouldBindJSON(&req); err != nil {
        c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid JSON data"})
        return
    }
    err := engine.SwitchEngineMode(req.EngineType)
    if err != nil {
        c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
        return
    }
    c.JSON(http.StatusOK, gin.H{"status": "Engine mode updated instantly to " + req.EngineType})
}

func (e *EngineWrapper) Stop() {
	fmt.Println("\nShutting down engine...")
	e.mutex.Lock()
	defer e.mutex.Unlock()

	fmt.Fprintln(e.stdin, "quit")
		
	done := make(chan error, 1)
	go func() {
		done <- e.cmd.Wait()
	}()

	select {
	case <-time.After(2 * time.Second):
		fmt.Println("Engine didn't quit in time, killing process...")
		e.cmd.Process.Kill()
	case <-done:
		fmt.Println("Engine exited gracefully.")
	}
}

func main() {
	err := godotenv.Load()
	if err != nil {
		log.Fatalf("Error loading .env file: %v", err)
	}
	path := os.Getenv("ENGINE_PATH")
	StartEngine(path)
	router := gin.Default()
	router.Use(cors.New(cors.Config{
		AllowOrigins:     []string{os.Getenv("FRONTEND_URL")}, 
		AllowMethods:     []string{"POST", "GET", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))
	router.POST("/analyze", handleAnalyze)
	router.POST("/engineSwitch", handleEngineSwitch)
	router.GET("ping", func(c *gin.Context) {
		fmt.Print("API end point hit")
		c.JSON(http.StatusOK, gin.H{
			"message" : "pong",
		})
	})

	srv := &http.Server{
		Addr:    ":8080",
		Handler: router,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %s\n", err)
		}
	}()

	<-quit
	fmt.Println("Shutdown signal received...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown:", err)
	}

	engine.Stop()

	fmt.Println("Server exiting.")
}

func handleAnalyze(c *gin.Context) {
	var req AnalysisRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid input"})
		return
	}

	engine.mutex.Lock()
	defer engine.mutex.Unlock()
	fmt.Println("Sending FEN to Engine:", req.FEN)
	fmt.Fprintf(engine.stdin, "position fen %s\n", req.FEN)
	fmt.Fprintf(engine.stdin, "go depth %d\n", req.Depth)

	var bestMove string
	var score int
	scanner := bufio.NewScanner(engine.stdout)

	for scanner.Scan() {
		line := scanner.Text()
		fmt.Println("Engine Output:", line)
	
		if strings.HasPrefix(line, "info") && strings.Contains(line, "score cp") {
        	fmt.Sscanf(line, "info score cp %d", &score)
    	}

		if strings.HasPrefix(line, "bestmove") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				bestMove = parts[1] 
			}
			break 
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"bestMove": bestMove,
		"score":    score,
	})
}