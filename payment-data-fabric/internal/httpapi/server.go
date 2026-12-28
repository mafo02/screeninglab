package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"screeninglab/payment-data-fabric/internal/generation"
	"screeninglab/payment-data-fabric/internal/repository"
	"screeninglab/payment-data-fabric/internal/wire"
	universe "screeninglab/synthetic-universe"
)

const maxPublishBody = 48 << 20

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	send(w, status, map[string]string{"code": code, "message": message})
}
func operationError(w http.ResponseWriter, err error) {
	var uncertain *repository.DurabilityError
	switch {
	case errors.As(err, &uncertain):
		send(w, 503, struct {
			Code           string                     `json:"code"`
			Message        string                     `json:"message"`
			Entry          repository.Entry           `json:"entry"`
			Representation *repository.Representation `json:"representation,omitempty"`
		}{"durability_uncertain", "visible mutation may not survive a crash; repeat the exact operation", uncertain.Entry, uncertain.Representation})
	case errors.Is(err, generation.ErrUnsupported):
		fail(w, 422, "unsupported_version", "unsupported generator or vocabulary")
	case errors.Is(err, generation.ErrUniverse):
		fail(w, 422, "universe_mismatch", "correlation universe differs from logical workload")
	case errors.Is(err, generation.ErrCorrelation):
		fail(w, 422, "correlation_integrity_failure", err.Error())
	case errors.Is(err, generation.ErrResources):
		fail(w, 413, "resource_limit", "generation input exceeds a resource limit")

	case errors.Is(err, repository.ErrConfiguration):
		fail(w, 422, "invalid_configuration", err.Error())
	case errors.Is(err, repository.ErrNotFound):
		fail(w, 404, "workload_not_found", "workload or artifact is absent")
	case errors.Is(err, repository.ErrUnavailable):
		fail(w, 404, "representation_unavailable", "materialization is absent")
	case errors.Is(err, repository.ErrConflict):
		fail(w, 409, "reference_conflict", "operation conflicts with the exact reference or lifecycle state")
	case errors.Is(err, repository.ErrRange):
		fail(w, 400, "invalid_ordinal_range", "invalid ordinal range or representation")
	case errors.Is(err, repository.ErrIntegrity):
		fail(w, 500, "integrity_failure", "stored artifact could not be verified")
	case errors.Is(err, repository.ErrLimit):
		fail(w, 413, "resource_limit", "resource limit exceeded")
	default:
		fail(w, 500, "storage_failure", "workload storage operation failed")
	}
}
func body(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(w, 415, "unsupported_content_type", "application/json required")
		return false
	}
	if r.URL.RawQuery != "" {
		fail(w, 400, "invalid_wire_representation", "operation takes no query parameters")
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		fail(w, 413, "resource_limit", "request body exceeds limit")
		return false
	}
	if err != nil || wire.Decode(data, target) != nil {
		fail(w, 400, "invalid_wire_representation", "invalid JSON request")
		return false
	}
	return true
}
func query(w http.ResponseWriter, r *http.Request, keys ...string) (url.Values, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err == nil && len(q) == len(keys) {
		for _, key := range keys {
			if len(q[key]) != 1 || q.Get(key) == "" {
				err = errors.New("invalid query member")
				break
			}
		}
		if err == nil && (q.Get("id") == "" || identity(q).Valid()) {
			return q, true
		}
	}
	fail(w, 400, "invalid_wire_representation", "invalid or ambiguous query")
	return nil, false
}
func identity(q url.Values) universe.Identity {
	return universe.Identity{ID: q.Get("id"), Version: q.Get("version")}
}
func New(s *repository.Store) http.Handler {
	mux := http.NewServeMux()
	mutation := make(chan struct{}, 1)
	retrieval := make(chan struct{}, 4)
	streams := make(chan struct{}, 2)
	bounded := func(slot chan struct{}, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
			default:
				fail(w, 503, "service_busy", "operation capacity reached")
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := query(w, r); ok {
			send(w, 200, map[string]string{"status": "HEALTHY"})
		}
	})
	mux.HandleFunc("GET /v1/workloads", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := query(w, r); ok {
			send(w, 200, map[string]any{"items": s.List()})
		}
	})
	mux.HandleFunc("POST /v1/workloads/publish", bounded(mutation, func(w http.ResponseWriter, r *http.Request) {
		var pub generation.Publication
		if !body(w, r, &pub, maxPublishBody) {
			return
		}
		entry, existing, err := s.Publish(pub)
		if err != nil {
			operationError(w, err)
			return
		}
		status := 201
		if existing {
			status = 200
		}
		send(w, status, entry)
	}))
	mux.HandleFunc("POST /v1/workloads/retire", bounded(mutation, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Workload repository.Reference `json:"workload"`
		}
		if !body(w, r, &request, 8192) {
			return
		}
		e, err := s.Retire(request.Workload)
		if err != nil {
			operationError(w, err)
			return
		}
		send(w, 200, e)
	}))
	mux.HandleFunc("GET /v1/workloads/reference", func(w http.ResponseWriter, r *http.Request) {
		q, ok := query(w, r, "id", "version")
		if !ok {
			return
		}
		entry, err := s.Lookup(identity(q))
		if err != nil {
			operationError(w, err)
			return
		}
		send(w, 200, entry)
	})
	mux.HandleFunc("GET /v1/workloads/artifact", bounded(retrieval, func(w http.ResponseWriter, r *http.Request) {
		q, ok := query(w, r, "id", "version", "file")
		if !ok {
			return
		}
		raw, err := s.LogicalArtifact(identity(q), q.Get("file"))
		if err != nil {
			operationError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		w.Header().Set("X-Artifact-SHA256", universe.Digest(raw))
		_, _ = w.Write(raw)
	}))
	for _, endpoint := range []string{"payments", "truth"} {
		mux.HandleFunc("GET /v1/workloads/"+endpoint, bounded(retrieval, func(w http.ResponseWriter, r *http.Request) {
			q, ok := query(w, r, "id", "version", "start", "count", "representation")
			if !ok {
				return
			}
			start, e1 := strconv.ParseUint(q.Get("start"), 10, 64)
			count, e2 := strconv.ParseUint(q.Get("count"), 10, 64)
			if e1 != nil || e2 != nil || strconv.FormatUint(start, 10) != q.Get("start") || strconv.FormatUint(count, 10) != q.Get("count") {
				operationError(w, repository.ErrRange)
				return
			}
			ref, rep, records, err := s.Range(identity(q), q.Get("representation"), start, count, endpoint == "truth")
			if err != nil {
				operationError(w, err)
				return
			}
			send(w, 200, struct {
				Workload        repository.Reference       `json:"workload"`
				Representation  string                     `json:"representation"`
				Materialization *repository.Representation `json:"materialization,omitempty"`
				Start           uint64                     `json:"start"`
				Records         []json.RawMessage          `json:"records"`
			}{ref, q.Get("representation"), rep, start, records})
		}))
	}
	mux.HandleFunc("POST /v1/workloads/materialize", bounded(mutation, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Workload repository.Reference `json:"workload"`
			Format   universe.Identity    `json:"format"`
		}
		if !body(w, r, &req, 8192) {
			return
		}
		rep, existing, err := s.Materialize(req.Workload, req.Format)
		if err != nil {
			operationError(w, err)
			return
		}
		status := 201
		if existing {
			status = 200
		}
		send(w, status, rep)
	}))
	mux.HandleFunc("GET /v1/workloads/materialization", func(w http.ResponseWriter, r *http.Request) {
		q, ok := query(w, r, "id", "version")
		if !ok {
			return
		}
		ref, m, err := s.Inspect(identity(q))
		if err != nil {
			operationError(w, err)
			return
		}
		send(w, 200, map[string]any{"reference": ref, "manifest": m})
	})
	mux.HandleFunc("GET /v1/workloads/materialization/artifact", bounded(streams, func(w http.ResponseWriter, r *http.Request) {
		q, ok := query(w, r, "id", "version", "file")
		if !ok {
			return
		}
		file, d, err := s.Stream(identity(q), q.Get("file"))
		if err != nil {
			operationError(w, err)
			return
		}
		defer file.Close()
		contentType := "application/jsonl"
		if d.File == "manifest.json" {
			contentType = "application/json"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", strconv.FormatInt(d.Bytes, 10))
		w.Header().Set("X-Artifact-SHA256", d.SHA256)
		_, _ = io.CopyN(w, file, d.Bytes)
	}))
	return mux
}
