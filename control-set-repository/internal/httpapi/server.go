package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"screeninglab/control-set-repository/internal/controlset"
	"screeninglab/control-set-repository/internal/repository"
)

const MaxRequestBytes int64 = 64 << 20
const maxConcurrentCompilations = 2

type API struct {
	listData     *listDataClient
	repository   *repository.Repository
	compileSlots chan struct{}
}
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type referenceResponse struct {
	Reference controlset.Reference `json:"reference"`
	State     string               `json:"state"`
}
type publishResponse struct {
	Reference controlset.Reference `json:"reference"`
	State     string               `json:"state"`
}
type listResponse struct {
	Items []repository.Entry `json:"items"`
}
type retireRequest struct {
	Reference controlset.Reference `json:"reference"`
}

func New(repo *repository.Repository) http.Handler {
	return newAPI(repo).handler()
}

func newAPI(repo *repository.Repository) *API {
	return &API{repository: repo, compileSlots: make(chan struct{}, maxConcurrentCompilations)}
}

func (a *API) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/control-sets/publish", requireMethod(http.MethodPost, a.publishFromDatasets))
	mux.HandleFunc("/health", requireMethod(http.MethodGet, a.health))
	mux.HandleFunc("/v1/control-sets/publish", requireMethod(http.MethodPost, a.publish))
	mux.HandleFunc("/v1/control-sets", requireMethod(http.MethodGet, a.list))
	mux.HandleFunc("/v1/control-sets/reference", requireMethod(http.MethodGet, a.reference))
	mux.HandleFunc("/v1/control-sets/artifact", requireMethod(http.MethodGet, a.artifact))
	mux.HandleFunc("/v1/control-sets/retire", requireMethod(http.MethodPost, a.retire))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "control_set_not_found", "requested endpoint was not found")
	})
	return mux
}

func requireMethod(method string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported for this operation")
			return
		}
		handler(w, r)
	}
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "health does not accept query parameters")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "HEALTHY"})
}
func (a *API) publish(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	a.compileSlots <- struct{}{}
	defer func() { <-a.compileSlots }()
	var request controlset.Publication
	if err := decodeRequest(w, r, &request); err != nil {
		return
	}
	entry, already, err := a.repository.Publish(request)
	if err != nil {
		code, status := publicationError(err)
		log.Printf("control-set publication failed id=%q version=%q code=%s elapsedMs=%d", request.Identity.ID, request.Identity.Version, code, time.Since(started).Milliseconds())
		message := publicMessage(code)
		var categorized *controlset.Error
		if errors.As(err, &categorized) && categorized.Category == controlset.IncompatibleSemantics {
			message = err.Error()
		}
		writeError(w, status, code, message)
		return
	}
	status := http.StatusCreated
	if already {
		status = http.StatusOK
	}
	log.Printf("control-set publication complete id=%q version=%q fingerprint=%s alreadyPresent=%t elapsedMs=%d", entry.Reference.ID, entry.Reference.Version, entry.Reference.SemanticFingerprint, already, time.Since(started).Milliseconds())
	writeJSON(w, status, publishResponse{entry.Reference, entry.State})
}
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "listing does not accept query parameters")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: a.repository.List()})
}
func (a *API) reference(w http.ResponseWriter, r *http.Request) {
	query, ok := exactQuery(w, r, []string{"id", "version"})
	if !ok {
		return
	}
	if controlset.ValidateIdentity(query.Get("id"), query.Get("version")) != nil {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query identity and version must be valid non-blank text")
		return
	}
	entry, found := a.repository.Lookup(query.Get("id"), query.Get("version"))
	if !found {
		writeError(w, http.StatusNotFound, "control_set_not_found", "requested Control Set was not found")
		return
	}
	writeJSON(w, http.StatusOK, referenceResponse{entry.Reference, entry.State})
}
func (a *API) artifact(w http.ResponseWriter, r *http.Request) {
	query, ok := exactQuery(w, r, []string{"id", "version", "file"})
	if !ok {
		return
	}
	if controlset.ValidateIdentity(query.Get("id"), query.Get("version")) != nil {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query identity and version must be valid non-blank text")
		return
	}
	name := query.Get("file")
	if name != "manifest.json" && name != "datasets.json" && name != "policies.json" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "file must be manifest.json, datasets.json or policies.json")
		return
	}
	content, found, err := a.repository.Artifact(query.Get("id"), query.Get("version"), name)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "repository_unavailable", "stored artifact could not be read")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "control_set_not_found", "requested Control Set artifact was not found")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}
func (a *API) retire(w http.ResponseWriter, r *http.Request) {
	var request retireRequest
	if err := decodeRequest(w, r, &request); err != nil {
		return
	}
	if err := controlset.ValidateReference(request.Reference); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "retirement requires an exact Control Set reference")
		return
	}
	entry, err := a.repository.Retire(request.Reference)
	if err != nil {
		code, status := publicationError(err)
		writeError(w, status, code, publicMessage(code))
		return
	}
	log.Printf("control-set retired id=%q version=%q fingerprint=%s", entry.Reference.ID, entry.Reference.Version, entry.Reference.SemanticFingerprint)
	writeJSON(w, http.StatusOK, referenceResponse{entry.Reference, entry.State})
}

func decodeRequest(w http.ResponseWriter, r *http.Request, target any) error {
	if !isJSONType(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_content_type", "Content-Type must use application/json")
		return errors.New("unsupported content type")
	}
	limited := io.LimitReader(r.Body, MaxRequestBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		writeError(w, http.StatusBadRequest, "malformed_request", "request body could not be read")
		return err
	}
	if int64(len(data)) > MaxRequestBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request exceeds configured byte limit")
		return errors.New("request too large")
	}
	if err := controlset.DecodeStrict(data, target); err != nil {
		writeError(w, http.StatusBadRequest, "malformed_request", "request body is not valid strict JSON for this operation")
		return err
	}
	return nil
}
func isJSONType(value string) bool {
	media, params, err := mime.ParseMediaType(value)
	if err != nil || !strings.EqualFold(media, "application/json") {
		return false
	}
	for name, value := range params {
		if strings.EqualFold(name, "charset") && !strings.EqualFold(value, "utf-8") {
			return false
		}
	}
	return true
}
func exactQuery(w http.ResponseWriter, r *http.Request, keys []string) (url.Values, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query parameters are malformed")
		return nil, false
	}
	if len(query) != len(keys) {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query parameters do not match this operation")
		return nil, false
	}
	allowed := make(map[string]bool, len(keys))
	for _, key := range keys {
		allowed[key] = true
		values, ok := query[key]
		if !ok || len(values) != 1 || values[0] == "" {
			writeError(w, http.StatusBadRequest, "invalid_wire_representation", "required query parameters must occur exactly once")
			return nil, false
		}
	}
	for key := range query {
		if !allowed[key] {
			writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query contains an unexpected parameter")
			return nil, false
		}
	}
	return query, true
}
func publicationError(err error) (string, int) {
	var storageFailure repository.StorageError
	if errors.As(err, &storageFailure) {
		return "internal_service_error", http.StatusInternalServerError
	}
	var categorized *controlset.Error
	if errors.As(err, &categorized) {
		switch categorized.Category {
		case controlset.IdentityConflict:
			return "control_set_reference_conflict", http.StatusConflict
		case controlset.IdentityNotFound:
			return "control_set_not_found", http.StatusNotFound
		case controlset.RequestTooLarge:
			return "request_too_large", http.StatusRequestEntityTooLarge
		case controlset.UnsupportedCapability:
			return "unsupported_capability", http.StatusConflict
		case controlset.ResourceLimit:
			return "insufficient_resources", http.StatusConflict
		case controlset.InvalidRepresentation:
			return "invalid_wire_representation", http.StatusBadRequest
		case controlset.IncompatibleSemantics:
			return "control_set_incompatible", http.StatusConflict
		}
	}
	return "control_set_incompatible", http.StatusConflict
}
func publicMessage(code string) string {
	switch code {
	case "control_set_reference_conflict":
		return "Control Set identity and version already exist with different exact content"
	case "unsupported_capability":
		return "Control Set requires an unsupported semantic capability"
	case "insufficient_resources":
		return "Control Set exceeds a repository resource limit"
	case "control_set_not_found":
		return "requested Control Set was not found"
	case "invalid_wire_representation":
		return "request does not match the canonical Control Set representation"
	default:
		return "Control Set is not compatible with the shared contract"
	}
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_service_error", "local repository operation failed")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSONError(w, status, errorBody{Code: code, Message: message})
}
func writeJSONError(w http.ResponseWriter, status int, body errorBody) {
	data, err := json.Marshal(body)
	if err != nil {
		http.Error(w, "internal repository failure", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
