use crate::control_set::{Attribution, PreparedSnapshot, Request};
use sha2::{Digest, Sha256};

pub const SEMANTIC_DIGEST_ALGORITHM: &str = "screeninglab-semantic-outcome-checksum-v1";

pub struct SemanticDigest {
    hash: Sha256,
    expected: usize,
    seen: usize,
    fingerprint: String,
}
impl SemanticDigest {
    pub fn new(count: usize, fingerprint: &str) -> Self {
        let mut hash = Sha256::new();
        hash.update(SEMANTIC_DIGEST_ALGORITHM.as_bytes());
        hash.update([0]);
        let mut d = Self {
            hash,
            expected: count,
            seen: 0,
            fingerprint: fingerprint.to_owned(),
        };
        d.count("pass.case_count", count as u64);
        d
    }
    pub fn accept(
        &mut self,
        ordinal: usize,
        outcome: &crate::control_set::Outcome,
        category: Option<&str>,
    ) -> Result<(), String> {
        if self.seen >= self.expected {
            return Err("too many outcomes in semantic digest".into());
        }
        self.count("case.ordinal", ordinal as u64);
        self.text("outcome.status", &outcome.status);
        self.text("outcome.decision", &outcome.decision);
        match &outcome.attribution {
            Attribution::Evaluation(a) => {
                self.text("attribution.kind", "evaluation");
                self.text("attribution.request_id", &a.request_id);
                self.text("attribution.evaluated_at", &a.evaluated_at);
                self.text("attribution.policy.id", &a.policy.id);
                self.text("attribution.policy.version", &a.policy.version);
                self.text("attribution.snapshot.id", &a.snapshot.id);
                self.text("attribution.snapshot.version", &a.snapshot.version);
                let fingerprint = self.fingerprint.clone();
                self.text("attribution.snapshot.semantic_fingerprint", &fingerprint);
            }
            Attribution::Unavailable(_) => {
                let category = category.ok_or("rejected outcome lacks a category")?;
                let token = match category {
                    "UNKNOWN_POLICY" => "unknown-policy",
                    "DUPLICATE_SUBJECT_ID" => "duplicate-subject-id",
                    _ => return Err("unsupported rejection category".into()),
                };
                self.text("attribution.kind", "unavailable");
                self.text("attribution.rejection_category", token);
            }
        }
        self.count("findings.count", outcome.findings.len() as u64);
        for finding in &outcome.findings {
            self.text("finding.subject_id", &finding.subject_id);
            self.text(
                "finding.source_identity.authority",
                &finding.source_identity.authority,
            );
            self.text(
                "finding.source_identity.source",
                &finding.source_identity.source,
            );
            self.text(
                "finding.source_identity.record_id",
                &finding.source_identity.record_id,
            );
            self.count("finding.evidence.count", finding.evidence.len() as u64);
            for e in &finding.evidence {
                self.name(
                    "evidence.subject_name",
                    &e.subject_name.value,
                    &e.subject_name.provenance.source,
                    &e.subject_name.provenance.record_reference,
                    &e.subject_name.provenance.attribute_reference,
                );
                self.name(
                    "evidence.listed_name",
                    &e.listed_name.value,
                    &e.listed_name.provenance.source,
                    &e.listed_name.provenance.record_reference,
                    &e.listed_name.provenance.attribute_reference,
                );
                self.text("evidence.strategy.id", &e.strategy.id);
                self.text("evidence.strategy.version", &e.strategy.version);
            }
        }
        self.seen += 1;
        Ok(())
    }
    pub fn finish(self) -> Result<String, String> {
        if self.seen != self.expected {
            return Err(format!(
                "semantic digest received {} of {} outcomes",
                self.seen, self.expected
            ));
        }
        Ok(format!("{:x}", self.hash.finalize()))
    }
    fn text(&mut self, tag: &str, value: &str) {
        self.frame(tag, value.as_bytes())
    }
    fn count(&mut self, tag: &str, value: u64) {
        self.frame(tag, &value.to_be_bytes())
    }
    fn frame(&mut self, tag: &str, payload: &[u8]) {
        self.hash.update((tag.len() as u32).to_be_bytes());
        self.hash.update(tag.as_bytes());
        self.hash.update((payload.len() as u64).to_be_bytes());
        self.hash.update(payload)
    }
    fn name(&mut self, prefix: &str, value: &str, source: &str, record: &str, attribute: &str) {
        self.text(&format!("{prefix}.value"), value);
        self.text(&format!("{prefix}.provenance.source"), source);
        self.text(&format!("{prefix}.provenance.record_reference"), record);
        self.text(
            &format!("{prefix}.provenance.attribute_reference"),
            attribute,
        )
    }
}

pub fn semantic_digest(
    snapshot: &PreparedSnapshot,
    requests: &[(usize, Request)],
) -> Result<String, String> {
    let mut digest = SemanticDigest::new(requests.len(), &snapshot.reference.semantic_fingerprint);
    for (ordinal, request) in requests {
        let (outcome, category) = snapshot.evaluate(request)?;
        digest.accept(*ordinal, &outcome, category.as_deref())?;
    }
    digest.finish()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::control_set;
    use serde::Deserialize;
    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct Case {
        #[serde(rename = "schemaVersion")]
        schema_version: String,
        ordinal: usize,
        request: Request,
        #[serde(rename = "expectedOutcomeOrigin")]
        expected_origin: String,
        #[serde(rename = "expectedOutcome")]
        expected: serde_json::Value,
    }
    #[test]
    fn ref06_all_cases_match_and_digest() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../benchmarks/fixtures/m1-baseline/reference-v1/REF-06");
        #[derive(Deserialize)]
        struct FixtureManifest {
            snapshot: Snapshot,
        }
        #[derive(Deserialize)]
        #[serde(rename_all = "camelCase")]
        struct Snapshot {
            id: String,
            version: String,
            semantic_fingerprint: String,
        }
        let manifest_bytes = std::fs::read(root.join("manifest.json")).unwrap();
        let dataset_bytes = std::fs::read(root.join("datasets.json")).unwrap();
        let policy_bytes = std::fs::read(root.join("policies.json")).unwrap();
        let manifest: FixtureManifest = crate::wire::decode(&manifest_bytes).unwrap();
        let snapshot = control_set::prepare_fixture(
            manifest.snapshot.id,
            manifest.snapshot.version,
            &manifest.snapshot.semantic_fingerprint,
            &dataset_bytes,
            &policy_bytes,
            root.display().to_string(),
        )
        .unwrap();
        let raw = std::fs::read_to_string(root.join("cases.jsonl")).unwrap();
        let mut cases = Vec::new();
        for line in raw.lines() {
            let case: Case = crate::wire::decode(line.as_bytes()).unwrap();
            let (outcome, _) = snapshot.evaluate(&case.request).unwrap();
            assert_eq!(case.schema_version, "screeninglab-fixture-case-v1");
            assert_eq!(case.expected_origin, "handcrafted");
            let mut expected = case.expected;
            if let Some(attribution) = expected
                .get_mut("attribution")
                .and_then(serde_json::Value::as_object_mut)
                && attribution.get("kind").and_then(serde_json::Value::as_str) == Some("evaluation")
            {
                attribution.insert("engine".into(), serde_json::json!({"name":crate::control_set::ENGINE_NAME,"version":crate::control_set::ENGINE_VERSION}));
            }
            let mut actual = serde_json::to_value(outcome).unwrap();
            if let Some(snapshot) = actual
                .get_mut("attribution")
                .and_then(serde_json::Value::as_object_mut)
                .and_then(|a| a.get_mut("snapshot"))
                .and_then(serde_json::Value::as_object_mut)
            {
                snapshot.remove("semanticFingerprint");
            }
            assert_eq!(actual, expected, "REF-06 case {}", case.ordinal);
            cases.push((case.ordinal, case.request));
        }
        assert_eq!(cases.len(), 1000);
        assert_eq!(
            semantic_digest(&snapshot, &cases).unwrap(),
            "de3c9dd32a157b90723bc7ea7e0e5bb4d771a38b2a8118aa3ccb916a5d98d8c9"
        );
    }
}
