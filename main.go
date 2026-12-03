package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/notnil/chess"
)

//go:embed web/index.html web/dist/app.js web/dist/app.css
var frontend embed.FS

type server struct {
	mu       sync.Mutex
	match    *match
	engine   engine
	models   modelSet
	dataDir  string
	auto     bool
	updating bool
	message  string
}

type settingsState struct {
	Available string `json:"available"`
	Active    string `json:"active"`
	Auto      bool   `json:"auto"`
	Updating  bool   `json:"updating"`
	Message   string `json:"message"`
}

func (s *server) settings() settingsState {
	return settingsState{s.models.version, s.match.model.version, s.auto, s.updating, s.message}
}

func (s *server) checkForUpdates() {
	if s.updating {
		return
	}
	s.updating = true
	current := s.models.version
	go func() {
		verify := func(ctx context.Context, path string) error {
			move, err := s.engine.move(ctx, path, nil)
			if err != nil {
				return err
			}
			game := chess.NewGame(chess.UseNotation(notation))
			return game.MoveStr(move)
		}
		set, err := downloadModels(filepath.Join(s.dataDir, "models"), "latest", current, verify)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.updating = false
		switch {
		case err != nil:
			log.Printf("Maia update failed: %v", err)
			s.message = "Update check failed. The installed Maia is still available."
		case set.version == "":
			s.message = "Maia is up to date."
		default:
			s.models = set
			s.message = "Maia " + set.version + " is ready for the next game."
		}
	}()
}

func (s *server) savePreference(value bool) error {
	if err := os.MkdirAll(s.dataDir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dataDir, ".settings-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(struct{ Auto bool }{value})
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dataDir, "settings.json")); err != nil {
		return err
	}
	s.auto = value
	return nil
}

func respond(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, code int, message string) {
	respond(w, code, map[string]string{"error": message})
}

func decode(w http.ResponseWriter, r *http.Request, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || decoder.Decode(new(any)) != io.EOF {
		fail(w, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	return true
}

type input struct {
	ID    uint64 `json:"id"`
	Ply   int    `json:"ply"`
	Move  string `json:"move"`
	Level int    `json:"level"`
	Color string `json:"color"`
	Auto  *bool  `json:"auto"`
}

func (s *server) routes(host string) http.Handler {
	_, port, _ := net.SplitHostPort(host)
	localhost := net.JoinHostPort("localhost", port)
	mux := http.NewServeMux()
	for route, asset := range map[string]string{
		"/{$}": "web/index.html", "/app.js": "web/dist/app.js", "/app.css": "web/dist/app.css",
	} {
		data, err := frontend.ReadFile(asset)
		if err != nil {
			panic(err)
		}
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, filepath.Base(asset), time.Time{}, strings.NewReader(string(data)))
		})
	}
	mux.HandleFunc("GET /api/game", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		respond(w, http.StatusOK, s.match.state())
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		respond(w, http.StatusOK, s.settings())
	})
	for _, action := range []string{"move", "new", "retry", "draw", "settings", "update"} {
		mux.HandleFunc("POST /api/"+action, func(w http.ResponseWriter, r *http.Request) {
			var in input
			if !decode(w, r, &in) {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.act(w, action, in)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if (r.Host != host && r.Host != localhost) || (origin != "" && origin != "http://"+r.Host) {
			fail(w, http.StatusForbidden, "Use the local URL printed in the terminal.")
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
			fail(w, http.StatusUnsupportedMediaType, "Expected application/json.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
}

func (s *server) act(w http.ResponseWriter, action string, in input) {
	m := s.match
	if action == "settings" || action == "update" {
		if action == "update" {
			s.checkForUpdates()
		} else if in.Auto == nil {
			fail(w, http.StatusBadRequest, "Missing update preference.")
			return
		} else if err := s.savePreference(*in.Auto); err != nil {
			log.Printf("Save update preference: %v", err)
			fail(w, http.StatusInternalServerError, "Could not save the update preference.")
			return
		}
		respond(w, http.StatusOK, s.settings())
		return
	}
	if action == "new" {
		if !validLevel(in.Level) || (in.Color != "white" && in.Color != "black") {
			fail(w, http.StatusBadRequest, "Choose a valid Maia level and color.")
			return
		}
		color := chess.White
		if in.Color == "black" {
			color = chess.Black
		}
		s.newGame(color, in.Level)
	} else {
		if m.id != in.ID || len(m.game.Moves()) != in.Ply || m.game.Outcome() != chess.NoOutcome {
			fail(w, http.StatusConflict, "The game has changed.")
			return
		}
		switch action {
		case "move":
			if m.game.Position().Turn() != m.color {
				fail(w, http.StatusConflict, "It is Maia's turn.")
				return
			}
			if err := m.play(in.Move); err != nil {
				fail(w, http.StatusBadRequest, "That move is not legal.")
				return
			}
			s.startBot()
		case "retry":
			if m.engineError == "" {
				fail(w, http.StatusConflict, "There is no Maia move to retry.")
				return
			}
			s.startBot()
		case "draw":
			method := m.drawMethod()
			if m.game.Position().Turn() != m.color || method == chess.NoMethod || m.game.Draw(method) != nil {
				fail(w, http.StatusConflict, "A draw cannot be claimed in this position.")
				return
			}
		}
	}
	respond(w, http.StatusOK, s.match.state())
}

func engineName() string {
	if runtime.GOOS == "windows" {
		return "lc0.exe"
	}
	return "lc0"
}

func run() error {
	port := flag.Int("port", 8765, "local HTTP port (0 for an available port)")
	enginePath := flag.String("engine", "", "path to the Lc0 executable")
	backend := flag.String("backend", "eigen", "Lc0 CPU backend")
	modelsPath := flag.String("models", "", "directory containing versioned Maia model sets")
	dataPath := flag.String("data", "", "directory for settings and model updates")
	fetch := flag.String("fetch-models", "", "download the baseline model set to this directory and exit")
	flag.Parse()

	if *fetch != "" {
		set, err := downloadModels(*fetch, "tags/"+baseline, "", nil)
		if err != nil {
			return err
		}
		fmt.Printf("Maia %s is ready in %s\n", set.version, set.dir)
		return nil
	}

	executable, err := os.Executable()
	if err != nil {
		return err
	}
	baseDir := filepath.Dir(executable)
	if *modelsPath == "" {
		*modelsPath = filepath.Join(baseDir, "models")
	}
	if *enginePath == "" {
		*enginePath = filepath.Join(baseDir, "engine", engineName())
	}
	if _, err := os.Stat(*enginePath); err != nil {
		return fmt.Errorf("Lc0 executable: %w", err)
	}
	absoluteEngine, err := filepath.Abs(*enginePath)
	if err != nil {
		return err
	}
	if *dataPath == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*dataPath = filepath.Join(config, "maia-local")
	}
	absoluteModels, err := filepath.Abs(*modelsPath)
	if err != nil {
		return err
	}
	absoluteData, err := filepath.Abs(*dataPath)
	if err != nil {
		return err
	}
	base, err := readModelSet(absoluteModels, baseline)
	if err != nil {
		return fmt.Errorf("bundled Maia weights: %w", err)
	}

	s := &server{
		engine:  engine{path: absoluteEngine, backend: *backend},
		models:  latestInstalled(filepath.Join(absoluteData, "models"), base),
		dataDir: absoluteData,
	}
	if data, err := os.ReadFile(filepath.Join(s.dataDir, "settings.json")); err == nil {
		var settings struct{ Auto bool }
		if json.Unmarshal(data, &settings) == nil {
			s.auto = settings.Auto
		}
	}

	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	defer listener.Close()
	s.newGame(chess.White, 1500)
	if s.auto {
		s.checkForUpdates()
	}
	host := listener.Addr().String()
	fmt.Printf("Maia Local is ready at http://%s\n", host)
	h := &http.Server{Handler: s.routes(host), ReadHeaderTimeout: 5 * time.Second}
	return h.Serve(listener)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
