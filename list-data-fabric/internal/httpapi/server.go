package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"

	"screeninglab/list-data-fabric/internal/generation"
	"screeninglab/list-data-fabric/internal/store"
	universe "screeninglab/synthetic-universe"
)

const MaxRequestBytes = 64 << 10

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"code": code, "message": message})
}

func storeError(w http.ResponseWriter, err error) {
	var uncertain *store.DurabilityError
	if errors.As(err, &uncertain) {
		send(w, 503, struct {
			Code    string      `json:"code"`
			Message string      `json:"message"`
			Entry   store.Entry `json:"entry"`
		}{"durability_uncertain", "mutation is visible, but crash durability could not be confirmed; retry the same operation", uncertain.Entry})
		return
	}
	switch {
	case errors.Is(err, store.ErrConflict):
		fail(w, 409, "reference_conflict", "dataset reference conflicts with the stored publication")
	case errors.Is(err, store.ErrNotFound):
		fail(w, 404, "dataset_not_found", "dataset does not exist")
	case errors.Is(err, generation.ErrUnsupported), errors.Is(err, universe.ErrUnsupported):
		fail(w, 422, "unsupported_version", err.Error())
	case errors.Is(err, store.ErrConfiguration):
		fail(w, 422, "invalid_configuration", err.Error())
	case errors.Is(err, store.ErrLimit):
		fail(w, 413, "resource_limit", "artifact exceeds a publication limit")
	case errors.Is(err, store.ErrIntegrity):
		fail(w, 500, "integrity_failure", "stored artifact failed integrity verification")
	default:
		fail(w, 500, "storage_failure", "dataset storage operation failed")
	}
}

func readBody(w http.ResponseWriter, r *http.Request, target any) bool {
	content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || content != "application/json" {
		fail(w, 415, "unsupported_content_type", "application/json required")
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, 413, "resource_limit", "request body exceeds 64 KiB")
		return false
	}
	if err != nil || decode(data, target) != nil {
		fail(w, 400, "invalid_wire_representation", "invalid JSON request")
		return false
	}
	return true
}

func query(w http.ResponseWriter, r *http.Request, artifact bool) (universe.Identity, string, bool) {
	args, err := url.ParseQuery(r.URL.RawQuery)
	id := universe.Identity{ID: args.Get("id"), Version: args.Get("version")}
	if err == nil && id.Valid() && len(args["id"]) == 1 && len(args["version"]) == 1 {
		if !artifact && len(args) == 2 {
			return id, "", true
		}
		file := args.Get("file")
		if artifact && len(args) == 3 && len(args["file"]) == 1 && store.ArtifactName(file) {
			return id, file, true
		}
	}
	fail(w, 400, "invalid_wire_representation", "invalid dataset query")
	return id, "", false
}

func noQuery(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.RawQuery == "" {
		return true
	}
	fail(w, 400, "invalid_wire_representation", "operation does not accept query parameters")
	return false
}

func New(s *store.Store) http.Handler {
	mux := http.NewServeMux()
	mutation := make(chan struct{}, 1)
	// Bound simultaneous artifact buffers and publication work.
	readers := make(chan struct{}, 2)
	acquire := func(w http.ResponseWriter, slot chan struct{}) bool {
		select {
		case slot <- struct{}{}:
			return true
		default:
			fail(w, 503, "service_busy", "operation capacity reached")
			return false
		}
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if noQuery(w, r) {
			send(w, 200, map[string]string{"status": "HEALTHY"})
		}
	})
	mux.HandleFunc("POST /v1/datasets/publish", func(w http.ResponseWriter, r *http.Request) {
		if !noQuery(w, r) || !acquire(w, mutation) {
			return
		}
		defer func() { <-mutation }()
		var request generation.Request
		if !readBody(w, r, &request) {
			return
		}
		entry, existing, err := s.Publish(request)
		if err != nil {
			storeError(w, err)
			return
		}
		status := 201
		if existing {
			status = 200
		}
		send(w, status, entry)
	})
	mux.HandleFunc("GET /v1/datasets", func(w http.ResponseWriter, r *http.Request) {
		if noQuery(w, r) {
			send(w, 200, map[string]any{"items": s.List()})
		}
	})
	mux.HandleFunc("GET /v1/datasets/reference", func(w http.ResponseWriter, r *http.Request) {
		id, _, ok := query(w, r, false)
		if !ok {
			return
		}
		entry, err := s.Lookup(id)
		if err != nil {
			storeError(w, err)
			return
		}
		send(w, 200, entry)
	})
	mux.HandleFunc("GET /v1/datasets/artifact", func(w http.ResponseWriter, r *http.Request) {
		id, file, ok := query(w, r, true)
		if !ok || !acquire(w, readers) {
			return
		}
		defer func() { <-readers }()
		data, err := s.Artifact(id, file)
		if err != nil {
			storeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /v1/datasets/retire", func(w http.ResponseWriter, r *http.Request) {
		if !noQuery(w, r) || !acquire(w, mutation) {
			return
		}
		defer func() { <-mutation }()
		var request struct {
			Reference store.Reference `json:"reference"`
		}
		if !readBody(w, r, &request) {
			return
		}
		entry, err := s.Retire(request.Reference)
		if err != nil {
			storeError(w, err)
			return
		}
		send(w, 200, entry)
	})
	return mux
}
