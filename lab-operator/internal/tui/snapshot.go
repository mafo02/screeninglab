package tui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

type ServiceStatus struct {
	Name     string
	Endpoint string
	State    string
	Checked  time.Time
	Detail   string
	Raw      map[string]any
}

type Item struct {
	Title     string
	Secondary string
	Raw       map[string]any
}

type Snapshot struct {
	Statuses         []ServiceStatus
	Jobs             []Item
	ControlSets      []Item
	Datasets         []Item
	PaymentWorkloads []Item
	NodeDescriptor   map[string]any
	Prepared         []Item
	Runs             []RunRecord
	Issues           []DiscoveryIssue
	LoadErrors       map[string]string
	Refreshed        time.Time
}

func RefreshSnapshot(ctx context.Context, cfg Config, healthTimeout, requestTimeout time.Duration, imports []string) Snapshot {
	var result Snapshot
	result.LoadErrors = make(map[string]string)
	client := NewClient(requestTimeout)
	var wg sync.WaitGroup
	var mu sync.Mutex
	statusResults := make([]ServiceStatus, 5)
	serviceConfigs := []struct {
		name, endpoint, path string
		limit                int64
	}{
		{"Manager", cfg.ManagerURL, "/health", MaxManagerJSON},
		{"Control Set Repository", cfg.RepositoryURL, "/health", MaxRepositoryJSON},
		{"List Data Fabric", cfg.ListDataURL, "/health", MaxListJSON},
		{"Payment Data Fabric", cfg.PaymentDataURL, "/health", MaxPaymentJSON},
	}
	for i, service := range serviceConfigs {
		i, service := i, service
		wg.Add(1)
		go func() {
			defer wg.Done()
			statusResults[i] = checkService(cfg, service.name, service.endpoint, service.path, healthTimeout, service.limit)
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); statusResults[4] = checkNode(cfg, healthTimeout) }()
	wg.Wait()
	result.Statuses = statusResults
	parallel := func(run func()) {
		wg.Add(1)
		go func() { defer wg.Done(); run() }()
	}
	load := func(name string, target *[]Item, base, path string, limit int64, format func(map[string]any) Item) {
		items, err := loadItems(ctx, client, base, path, "items", limit, format)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			result.LoadErrors[name] = safeText(err.Error(), MaxDiagnostic)
			return
		}
		*target = items
	}
	parallel(func() { load("jobs", &result.Jobs, cfg.ManagerURL, "/v1/jobs", MaxManagerJSON, jobItem) })
	parallel(func() {
		load("control-sets", &result.ControlSets, cfg.RepositoryURL, "/v1/control-sets", MaxRepositoryJSON, controlSetItem)
	})
	parallel(func() { load("datasets", &result.Datasets, cfg.ListDataURL, "/v1/datasets", MaxListJSON, datasetItem) })
	parallel(func() {
		load("payment-workloads", &result.PaymentWorkloads, cfg.PaymentDataURL, "/v1/workloads", MaxPaymentJSON, paymentItem)
	})
	for _, status := range statusResults {
		if status.Name == "Screening Node" && status.Raw != nil {
			result.NodeDescriptor = status.Raw
		}
		if status.Name == "Screening Node" && status.State == "HEALTHY" {
			parallel(func() {
				items, err := loadItems(ctx, client, cfg.NodeURL, "/v1/prepared-control-sets", "items", MaxNodeJSON, preparedItem)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					result.LoadErrors["prepared"] = safeText(err.Error(), MaxDiagnostic)
				} else {
					result.Prepared = items
				}
			})
			break
		}
	}
	wg.Wait()
	result.Runs, result.Issues, _ = DiscoverRuns(cfg.ResultsRoot, imports)
	result.Refreshed = time.Now()
	return result
}

func checkService(cfg Config, name, endpoint, path string, timeout time.Duration, limit int64) ServiceStatus {
	status := ServiceStatus{Name: name, Endpoint: endpoint, Checked: time.Now()}
	if stringsTrim(endpoint) == "" {
		status.State, status.Detail = "NOT CONFIGURED", "endpoint is empty"
		return status
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client := NewClient(timeout)
	_, data, err := client.Get(ctx, endpoint, path, nil, limit)
	if err != nil {
		status.State = healthErrorState(err)
		status.Detail = safeText(err.Error(), MaxDiagnostic)
		return status
	}
	value, err := decodeObject(data)
	if err != nil {
		status.State = "INVALID RESPONSE"
		status.Detail = safeText(err.Error(), MaxDiagnostic)
		return status
	}
	status.Raw = value
	provided := stringAt(value, "status")
	if provided == "" {
		provided = stringAt(value, "readiness")
	}
	if strings.EqualFold(provided, "HEALTHY") || provided == "READY" || provided == "READY_FOR_SCREENING" {
		status.State = "HEALTHY"
		status.Detail = safeText(provided, 128)
	} else if provided == "" {
		status.State = "INVALID RESPONSE"
		status.Detail = "health response has no recognized status/readiness"
	} else {
		status.State = "UNHEALTHY"
		status.Detail = safeText(provided, 128)
	}
	return status
}

func checkNode(cfg Config, timeout time.Duration) ServiceStatus {
	status := ServiceStatus{Name: "Screening Node", Endpoint: cfg.NodeURL, Checked: time.Now()}
	if stringsTrim(cfg.NodeURL) == "" {
		status.State, status.Detail = "NOT CONFIGURED", "node endpoint is empty"
		return status
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client := NewClient(timeout)
	_, data, err := client.Get(ctx, cfg.NodeURL, "/v1/node", nil, MaxNodeJSON)
	if err != nil {
		status.State, status.Detail = healthErrorState(err), safeText(err.Error(), MaxDiagnostic)
		return status
	}
	value, err := decodeObject(data)
	if err != nil {
		status.State, status.Detail = "INVALID RESPONSE", safeText(err.Error(), MaxDiagnostic)
		return status
	}
	status.Raw = value
	health := stringAt(value, "health")
	ready, readyOK := value["ready"].(bool)
	if health == "" || !readyOK {
		status.State, status.Detail = "INVALID RESPONSE", "node descriptor has no readiness field"
	} else if health == "HEALTHY" && ready {
		status.State, status.Detail = "HEALTHY", "health=HEALTHY · ready=true"
	} else if health == "HEALTHY" && !ready {
		status.State, status.Detail = "DEGRADED / NOT READY", "health=HEALTHY · ready=false"
	} else {
		status.State, status.Detail = "UNHEALTHY", "health="+safeText(health, 100)+fmt.Sprintf(" · ready=%t", ready)
	}
	return status
}

func healthErrorState(err error) string {
	var api *APIError
	var netErr net.Error
	if errors.As(err, &api) {
		return "UNHEALTHY HTTP"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return "TIMEOUT"
	}
	return "UNREACHABLE"
}

func loadItems(ctx context.Context, client *Client, base, path, field string, limit int64, format func(map[string]any) Item) ([]Item, error) {
	if base == "" {
		return nil, nil
	}
	_, data, err := client.Get(ctx, base, path, nil, limit)
	if err != nil {
		return nil, err
	}
	root, err := decodeObject(data)
	if err != nil {
		return nil, err
	}
	values, ok := root[field].([]any)
	if !ok {
		return nil, fmt.Errorf("%s response has no %s array", path, field)
	}
	items := make([]Item, 0, len(values))
	for _, value := range values {
		object, ok := value.(map[string]any)
		if !ok {
			continue
		}
		items = append(items, format(object))
	}
	return items, nil
}

func jobItem(raw map[string]any) Item {
	definition, _ := raw["job"].(map[string]any)
	if definition == nil {
		definition = raw
	}
	id := identityString(pathObject(definition, "identity"))
	workload := "workload unavailable"
	if fixture := pathObject(definition, "fixture"); fixture != nil {
		workload = "fixture " + identityString(fixture)
	}
	if suite := pathObject(definition, "suite"); suite != nil {
		workload = "suite " + identityString(suite) + " / " + stringAt(suite, "workloadId")
	}
	if source := pathObject(definition, "sourceSuite"); source != nil {
		workload = "source suite " + identityString(source) + " / " + stringAt(source, "workloadId")
	}
	if payment := pathObject(definition, "paymentSource"); payment != nil {
		workload = "payment " + identityString(pathObject(payment, "reference")) + " range " + numberAt(payment, "start") + "+" + numberAt(payment, "count") + " / " + stringAt(payment, "representation")
	}
	profile := identityString(pathObject(definition, "measurementProfile"))
	if profile == "" {
		profile = "unavailable"
	}
	concurrency := numberAt(pathObject(definition, "workload"), "concurrency")
	if concurrency == "" {
		concurrency = stringAt(pathObject(definition, "workload"), "type")
	}
	return Item{Title: id + "  node " + defaultText(stringAt(definition, "nodeId"), "unavailable"), Secondary: workload + " · " + profile + " · concurrency " + defaultText(concurrency, "unavailable"), Raw: raw}
}

func controlSetItem(raw map[string]any) Item {
	ref := pathObject(raw, "reference")
	if ref == nil {
		ref = raw
	}
	return Item{Title: referenceLabel(ref), Secondary: stringAt(raw, "state") + " · semantic " + stringAt(ref, "semanticFingerprint"), Raw: raw}
}

func datasetItem(raw map[string]any) Item {
	ref := pathObject(raw, "reference")
	if ref == nil {
		ref = raw
	}
	return Item{Title: identityString(ref), Secondary: stringAt(raw, "state") + " · " + stringAt(ref, "contentFingerprint") + " · manifest " + stringAt(ref, "manifestSha256"), Raw: raw}
}

func paymentItem(raw map[string]any) Item {
	ref := pathObject(raw, "reference")
	if ref == nil {
		ref = raw
	}
	return Item{Title: identityString(ref), Secondary: stringAt(raw, "state") + " · config " + stringAt(ref, "configurationFingerprint") + " · manifest " + stringAt(ref, "manifestSha256"), Raw: raw}
}

func preparedItem(raw map[string]any) Item {
	ref := pathObject(raw, "controlSet")
	if ref == nil {
		ref = raw
	}
	return Item{Title: identityString(ref), Secondary: stringAt(raw, "state") + " · " + stringAt(ref, "semanticFingerprint"), Raw: raw}
}

func defaultText(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func stringsTrim(value string) string {
	return strings.TrimSpace(value)
}

func parseQuery(key, value string) url.Values {
	return url.Values{key: []string{value}}
}

func referenceLabel(ref map[string]any) string {
	if ref == nil {
		return "unknown identity"
	}
	if label := identityString(pathObject(ref, "identity")); label != "" {
		return label
	}
	if label := identityString(ref); label != "" {
		return label
	}
	return "unknown identity"
}
