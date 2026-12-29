package tui

import (
	"encoding/json"
	"fmt"
	"strings"
)

var assessmentScopes = []string{"functional", "apiPerformance", "kernelBenchmark", "technicalMetrics"}

func comparisonDetailLines(result map[string]any) []string {
	lines := []string{
		"Baseline Run: " + safeText(stringAt(result, "baselineRunId"), 120),
		"Comparison Run: " + safeText(stringAt(result, "comparisonRunId"), 120),
		"Manager classifications (authoritative)",
	}
	for _, scope := range assessmentScopes {
		assessment, _ := result[scope].(map[string]any)
		if assessment == nil {
			lines = append(lines, "  "+scope+": unavailable")
			continue
		}
		classification := stringAt(assessment, "classification")
		if classification == "" {
			classification = "unavailable"
		}
		lines = append(lines, "  "+scope+": "+safeText(classification, 120))
		if values, ok := assessment["reasons"].([]any); ok {
			for _, reason := range values {
				lines = append(lines, "    reason: "+safeText(fmt.Sprint(reason), 300))
			}
		}
	}
	if details := pathObject(result, "functionalDetails"); details != nil {
		if equivalent, ok := details["equivalent"].(bool); ok {
			lines = append(lines, fmt.Sprintf("Functional equivalence: %t", equivalent))
		} else {
			lines = append(lines, "Functional equivalence: unavailable")
		}
		lines = append(lines, "Functional details:")
		lines = append(lines, strings.Split(prettyJSON(details), "\n")...)
	}
	metrics, _ := result["metrics"].([]any)
	lines = append(lines, "Metric comparison (baseline → comparison; signed delta keeps Manager denominator direction)")
	if len(metrics) == 0 {
		lines = append(lines, "  No comparable metric rows were returned.")
	} else {
		for _, value := range metrics {
			metric, _ := value.(map[string]any)
			if metric == nil {
				continue
			}
			name := safeText(stringAt(metric, "name"), 120)
			scope := safeText(stringAt(metric, "scope"), 120)
			unit := safeText(stringAt(metric, "unit"), 80)
			left, leftOK := metric["baseline"]
			right, rightOK := metric["comparison"]
			line := fmt.Sprintf("  %s [%s]: %s → %s %s", name, scope, optionalNumber(left, leftOK), optionalNumber(right, rightOK), unit)
			if delta, ok := metric["absoluteDifference"]; ok {
				line += " · Δ " + optionalNumber(delta, true) + " " + unit
			} else {
				line += " · Δ unavailable"
			}
			if delta, ok := metric["relativeDifference"]; ok {
				line += " · relative " + optionalNumber(delta, true)
			} else {
				line += " · relative unavailable"
			}
			line += fmt.Sprintf(" · samples %s/%s", optionalNumber(metric["samplesBaseline"], metric["samplesBaseline"] != nil), optionalNumber(metric["samplesComparison"], metric["samplesComparison"] != nil))
			lines = append(lines, line)
		}
	}
	if limits, ok := result["limitations"].([]any); ok && len(limits) > 0 {
		lines = append(lines, "Limitations")
		for _, limit := range limits {
			lines = append(lines, "  "+safeText(fmt.Sprint(limit), 400))
		}
	}
	lines = append(lines, "", "Complete Manager response (JSON)")
	pretty := prettyJSON(result)
	lines = append(lines, strings.Split(pretty, "\n")...)
	return lines
}

func optionalNumber(value any, available bool) string {
	if !available || value == nil {
		return "unavailable"
	}
	if number, ok := value.(json.Number); ok {
		return number.String()
	}
	return safeText(fmt.Sprint(value), 80)
}
