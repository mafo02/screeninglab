package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"screeninglab/control-set-repository/internal/controlset"
	"screeninglab/control-set-repository/internal/repository"
)

type datasetReference struct {
	ID                 string `json:"id"`
	Version            string `json:"version"`
	ContentFingerprint string `json:"contentFingerprint"`
	ManifestSHA256     string `json:"manifestSha256"`
}

type publicationFromDatasets struct {
	Identity     controlset.Identity   `json:"identity"`
	Datasets     []datasetReference    `json:"datasets"`
	PoliciesJSON string                `json:"policiesJson"`
	Provenance   controlset.Provenance `json:"publicationProvenance"`
}

type listDataClient struct {
	base   url.URL
	client http.Client
}

func WithListData(repo *repository.Repository, address string) (http.Handler, error) {
	a := newAPI(repo)
	if address != "" {
		base, err := url.Parse(address)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
			return nil, errors.New("invalid List Data Fabric base URL")
		}
		a.listData = &listDataClient{base: *base, client: http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	}
	return a.handler(), nil
}

func hashBytes(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func (f *listDataClient) artifact(r *http.Request, ref datasetReference, file string, limit int64) ([]byte, int, error) {
	endpoint := f.base
	endpoint.Path = "/v1/datasets/artifact"
	endpoint.RawQuery = url.Values{"id": {ref.ID}, "version": {ref.Version}, "file": {file}}.Encode()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, 502, err
	}
	response, err := f.client.Do(req)
	if err != nil {
		return nil, 503, err
	}
	defer response.Body.Close()
	if response.StatusCode == 404 {
		return nil, 404, errors.New("dataset not found")
	}
	if response.StatusCode >= 500 {
		return nil, 503, errors.New("fabric unavailable")
	}
	if response.StatusCode != 200 {
		return nil, 502, errors.New("invalid artifact response")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, 502, errors.New("artifact cannot be retrieved within limit")
	}
	return data, 200, nil
}

func (f *listDataClient) resolve(r *http.Request, ref datasetReference, limit int64) ([]byte, int, error) {
	data, status, err := f.artifact(r, ref, "manifest.json", 64<<10)
	if err != nil {
		return nil, status, err
	}
	var manifest struct {
		SchemaVersion      string              `json:"schemaVersion"`
		Identity           controlset.Identity `json:"identity"`
		ContentFingerprint string              `json:"contentFingerprint"`
		Payloads           []struct {
			File   string `json:"file"`
			Bytes  int64  `json:"bytes"`
			SHA256 string `json:"sha256"`
		} `json:"payloads"`
	}
	var wire map[string]any
	if hashBytes(data) != ref.ManifestSHA256 || controlset.DecodeStrict(data, &wire) != nil || json.Unmarshal(data, &manifest) != nil || manifest.SchemaVersion != "screeninglab-dataset-artifact-v1" || manifest.Identity != (controlset.Identity{ID: ref.ID, Version: ref.Version}) || manifest.ContentFingerprint != ref.ContentFingerprint {
		return nil, 409, errors.New("dataset manifest differs from exact reference")
	}
	var found bool
	var size int64
	var payloadHash string
	for _, descriptor := range manifest.Payloads {
		if descriptor.File != "datasets.json" {
			continue
		}
		if found || descriptor.Bytes <= 0 || descriptor.Bytes > limit {
			return nil, 409, errors.New("dataset payload descriptor is invalid or exceeds repository limit")
		}
		found = true
		size = descriptor.Bytes
		payloadHash = descriptor.SHA256
	}
	if !found {
		return nil, 409, errors.New("dataset payload descriptor is missing")
	}
	data, status, err = f.artifact(r, ref, "datasets.json", size)
	if err != nil {
		return nil, status, err
	}
	if int64(len(data)) != size || hashBytes(data) != payloadHash || hashBytes(append([]byte("screeninglab-dataset-content-v1\x00"), data...)) != ref.ContentFingerprint {
		return nil, 409, errors.New("canonical dataset bytes differ from verified descriptor")
	}
	return data, 200, nil
}

func (a *API) publishFromDatasets(w http.ResponseWriter, r *http.Request) {
	if a.listData == nil {
		writeError(w, 503, "fabric_unavailable", "List Data Fabric is not configured")
		return
	}
	select {
	case a.compileSlots <- struct{}{}:
		defer func() { <-a.compileSlots }()
	case <-r.Context().Done():
		return
	}
	var request publicationFromDatasets
	if r.URL.RawQuery != "" {
		writeError(w, 400, "invalid_wire_representation", "publication does not accept query parameters")
		return
	}
	if decodeRequest(w, r, &request) != nil {
		return
	}
	if len(request.Datasets) == 0 || len(request.Datasets) > 16 || strings.TrimSpace(request.Provenance.Kind) == "" || strings.TrimSpace(request.Provenance.SourceReference) == "" {
		writeError(w, 400, "invalid_wire_representation", "provide between 1 and 16 exact datasets and publication provenance")
		return
	}
	identities := make([]controlset.Identity, len(request.Datasets))
	seen := make(map[controlset.Identity]bool)
	for i, ref := range request.Datasets {
		id := controlset.Identity{ID: ref.ID, Version: ref.Version}
		if seen[id] || controlset.ValidateReference(controlset.Reference{ID: ref.ID, Version: ref.Version, SemanticFingerprint: ref.ContentFingerprint, ManifestSHA256: ref.ManifestSHA256}) != nil {
			writeError(w, 400, "invalid_wire_representation", "invalid or duplicate dataset reference")
			return
		}
		seen[id] = true
		identities[i] = id
	}
	inputs := make([][]byte, 0, len(identities))
	remaining := repository.ArtifactMaxBytes
	for _, ref := range request.Datasets {
		data, status, err := a.listData.resolve(r, ref, remaining)
		if err != nil {
			codes := map[int]string{404: "dataset_not_found", 409: "dataset_reference_conflict", 502: "artifact_integrity_mismatch", 503: "fabric_unavailable"}
			writeError(w, status, codes[status], err.Error())
			return
		}
		remaining -= int64(len(data))
		inputs = append(inputs, data)
	}
	assembled, err := controlset.AssembleDatasetInputs(identities, inputs, repository.ArtifactMaxBytes)
	if err != nil {
		writeError(w, 409, "dataset_reference_conflict", "canonical dataset payload does not match its reference")
		return
	}
	// Preserve the node manifest shape by storing an ordered provenance document
	// inside the existing sourceReference string.
	provenance, _ := json.Marshal(struct {
		Source   controlset.Provenance `json:"source"`
		Datasets []datasetReference    `json:"datasets"`
	}{request.Provenance, request.Datasets})
	entry, existing, err := a.repository.Publish(controlset.Publication{Identity: request.Identity, DatasetsJSON: string(assembled), PoliciesJSON: request.PoliciesJSON, PublicationProvenance: controlset.Provenance{Kind: "list-data-datasets-v1", SourceReference: string(provenance)}})
	if err != nil {
		code, status := publicationError(err)
		writeError(w, status, code, publicMessage(code))
		return
	}
	status := 201
	if existing {
		status = 200
	}
	writeJSON(w, status, publishResponse{entry.Reference, entry.State})
}
