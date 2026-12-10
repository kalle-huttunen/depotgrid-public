// Command git-http-server wraps git-http-backend with Go's standard net/http/cgi
// handler so the local k3d Flux source-controller reconciles genuine Git Smart HTTP
// repositories without external web server dependencies.
package main

import (
	"log"
	"net/http"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	root := os.Getenv("GIT_PROJECT_ROOT")
	if root == "" {
		root = "/srv/git"
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	execOut, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		log.Fatalf("resolve git --exec-path: %v", err)
	}
	backendPath := filepath.Join(strings.TrimSpace(string(execOut)), "git-http-backend")
	if _, err := os.Stat(backendPath); err != nil {
		log.Fatalf("git-http-backend missing at %s: %v", backendPath, err)
	}

	handler := &cgi.Handler{
		Path: backendPath,
		Dir:  root,
		Env: []string{
			"GIT_PROJECT_ROOT=" + root,
			"GIT_HTTP_EXPORT_ALL=1",
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=safe.directory",
			"GIT_CONFIG_VALUE_0=*",
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/", handler)

	log.Printf("git-http-server listening on %s (backend=%s root=%s)", addr, backendPath, root)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("listen: %v", err)
	}
}
