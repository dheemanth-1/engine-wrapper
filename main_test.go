package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
)


func TestMain(m *testing.M) {
	err := godotenv.Load()
	if err != nil {
		log.Fatalf("Error loading .env file: %v", err)
	}
	StartEngine(os.Getenv("ENGINE_PATH"))
	code := m.Run()

	if engine != nil {
		engine.Stop()
	}

	os.Exit(code)
}

func TestAnalyzeEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.Default()
	router.POST("/analyze", handleAnalyze)

	body := AnalysisRequest{
		FEN:   "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1",
		Depth: 2,
	}
	
	jsonValue, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", "/analyze", bytes.NewBuffer(jsonValue))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	
	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)

	_, moveExists := response["bestMove"]
	_, scoreExists := response["score"]

	assert.True(t, moveExists, "Response should contain bestMove")
	assert.True(t, scoreExists, "Response should contain score")
}