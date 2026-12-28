package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"screeninglab/lab-instance-manager/internal/lab"
)

type API struct {
	manager *lab.Manager
}

func New(manager *lab.Manager) http.Handler {
	api := &API{manager: manager}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", api.health)
	mux.HandleFunc("/v1/jobs", api.jobs)
	mux.HandleFunc("/v1/runs", api.runs)
	mux.HandleFunc("/v2/generated-runs", api.generatedRun)
	mux.HandleFunc("/v1/runs/", api.run)
	mux.HandleFunc("/v1/comparisons", api.compare)
	mux.HandleFunc("/", api.notFound)
	return mux
}

func (a *API) compare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported")
		return
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_content_type", "Content-Type must use application/json")
		return
	}
	var body struct {
		BaselineRunID   string `json:"baselineRunId"`
		ComparisonRunID string `json:"comparisonRunId"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, lab.RequestBodyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF || body.BaselineRunID == "" || body.ComparisonRunID == "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "comparison requires exact baseline and comparison Run IDs")
		return
	}
	result, err := a.manager.Compare(body.BaselineRunID, body.ComparisonRunID)
	if err != nil {
		var apiError *lab.APIError
		if errors.As(err, &apiError) {
			writeError(w, apiError.Status, apiError.Code, apiError.Message)
		} else {
			writeError(w, http.StatusInternalServerError, "internal_service_error", "Run comparison failed")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "HEALTHY"})
}

func (a *API) jobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": a.manager.Jobs()})
}

func (a *API) runs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported")
		return
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_content_type", "Content-Type must use application/json")
		return
	}
	reader := http.MaxBytesReader(w, r.Body, lab.RequestBodyLimit)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var body struct {
		Job               lab.Identity `json:"job"`
		RepetitionGroupID string       `json:"repetitionGroupId,omitempty"`
		RepetitionOrdinal int          `json:"repetitionOrdinal,omitempty"`
	}
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds manager limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_wire_representation", "request must contain one Job identity")
		}
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF || strings.TrimSpace(body.Job.ID) == "" || strings.TrimSpace(body.Job.Version) == "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "request must contain one Job identity")
		return
	}
	run, err := a.manager.SubmitRepetition(body.Job, body.RepetitionGroupID, body.RepetitionOrdinal)
	if err != nil {
		var apiError *lab.APIError
		if errors.As(err, &apiError) {
			writeError(w, apiError.Status, apiError.Code, apiError.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_service_error", "manager operation failed")
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (a *API) run(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/kernel-report") {
		a.associateKernelReport(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "HTTP method is not supported")
		return
	}
	runID := strings.TrimPrefix(r.URL.Path, "/v1/runs/")
	if runID == "" || strings.Contains(runID, "/") || r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "exact Run ID is required")
		return
	}
	run, err := a.manager.GetRun(runID)
	if err != nil {
		var apiError *lab.APIError
		if errors.As(err, &apiError) {
			writeError(w, apiError.Status, apiError.Code, apiError.Message)
		} else {
			writeError(w, http.StatusInternalServerError, "internal_service_error", "Run record could not be read")
		}
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (a *API) associateKernelReport(w http.ResponseWriter, r *http.Request) {
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_content_type", "Content-Type must use application/json")
		return
	}
	runID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/runs/"), "/kernel-report")
	if runID == "" || strings.Contains(runID, "/") || r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "exact Run ID is required")
		return
	}
	var body struct {
		ReportPath string `json:"reportPath"`
		SHA256     string `json:"sha256"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, lab.RequestBodyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "request must contain one reportPath and sha256")
		return
	}
	run, err := a.manager.AssociateKernelReport(runID, body.ReportPath, body.SHA256)
	if err != nil {
		var apiError *lab.APIError
		if errors.As(err, &apiError) {
			writeError(w, apiError.Status, apiError.Code, apiError.Message)
		} else {
			writeError(w, http.StatusInternalServerError, "internal_service_error", "kernel report association failed")
		}
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (a *API) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "endpoint_not_found", "requested manager endpoint was not found")
}

func isJSON(value string) bool {
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		return false
	}
	for key, value := range params {
		if strings.EqualFold(key, "charset") && !strings.EqualFold(value, "utf-8") {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func (a *API) generatedRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_wire_representation", "POST required")
		return
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_content_type", "application/json required")
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, http.StatusBadRequest, "invalid_wire_representation", "query parameters are not supported")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, lab.RequestBodyLimit))
	if err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			writeError(w, 413, "request_too_large", "request exceeds manager limit")
		} else {
			writeError(w, 400, "invalid_wire_representation", "request could not be read")
		}
		return
	}
	run, err := a.manager.SubmitGenerated(raw)
	if err != nil {
		var apiError *lab.APIError
		if errors.As(err, &apiError) {
			writeError(w, apiError.Status, apiError.Code, apiError.Message)
		} else {
			writeError(w, 500, "internal_service_error", "manager operation failed")
		}
		return
	}
	writeJSON(w, http.StatusCreated, run)
}
