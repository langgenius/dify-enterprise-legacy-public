package shader

import (
	"encoding/json"
	"net/http"
	"os"
)

const (
	respFile = "/app/resp-file"
	port     = ":8080"
)

func runHttpServer() {
	http.HandleFunc("/result", respHandler)
	err := http.ListenAndServe(port, nil)
	if err != nil {
		logger.Error("http server failed", "error", err)
		os.Exit(1)
	}
}

func respHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	l, err := readFromFile(respFile)
	if err != nil {
		w.Write([]byte("{}"))
		return
	}
	err = json.NewEncoder(w).Encode(l)
	if err != nil {
		http.Error(w, "Error encoding response", http.StatusInternalServerError)
	}
}
