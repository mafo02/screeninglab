use crate::normalization::{normalize, permitted_listed_name};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::Arc;

pub const ENGINE_NAME: &str = "rust-reference-screening-engine";
pub const ENGINE_VERSION: &str = "1";
pub const MAX_RESULT_BYTES: usize = 16 * 1024 * 1024;
pub const MAX_PREPARED_NAMES: usize = 2_000_000;
const FINGERPRINT_ALGORITHM: &str = "screeninglab-compiled-snapshot-semantics-v1";
const DATASET_SCHEMA: &str = "screeninglab-fixture-datasets-v1";
const POLICY_SCHEMA: &str = "screeninglab-fixture-policies-v1";
const MANIFEST_SCHEMA: &str = "screeninglab-control-set-manifest-v1";

fn add_prepared_name_count(current: usize, additional: usize) -> Result<usize, &'static str> {
    let total = current
        .checked_add(additional)
        .ok_or("prepared-name count overflow")?;
    if total > MAX_PREPARED_NAMES {
        return Err("prepared-name count exceeds limit");
    }
    Ok(total)
}

#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Identity {
    pub id: String,
    pub version: String,
}
#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Reference {
    pub id: String,
    pub version: String,
    #[serde(rename = "semanticFingerprint")]
    pub semantic_fingerprint: String,
    #[serde(rename = "manifestSha256")]
    pub manifest_sha256: String,
}
#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct VersionedId {
    pub id: String,
    pub version: String,
}
#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Capability {
    pub kind: String,
    pub id: String,
    pub version: String,
}
#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Provenance {
    pub kind: String,
    #[serde(rename = "sourceReference")]
    pub source_reference: String,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct NameProvenance {
    pub source: String,
    #[serde(rename = "recordReference")]
    pub record_reference: String,
    #[serde(rename = "attributeReference")]
    pub attribute_reference: String,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct IdentityName {
    pub value: String,
    pub provenance: NameProvenance,
}
#[derive(Clone, Debug, Deserialize, Eq, Hash, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct SourceIdentity {
    pub authority: String,
    pub source: String,
    #[serde(rename = "recordId")]
    pub record_id: String,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Designation {
    pub programme: String,
    pub value: String,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Record {
    #[serde(rename = "sourceIdentity")]
    pub source_identity: SourceIdentity,
    pub names: Vec<IdentityName>,
    pub designations: Vec<Designation>,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Dataset {
    pub identity: Identity,
    pub records: Vec<Record>,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct DatasetsPayload {
    #[serde(rename = "schemaVersion")]
    pub schema_version: String,
    pub datasets: Vec<Dataset>,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Policy {
    pub identity: Identity,
    #[serde(rename = "applicableRoles")]
    pub applicable_roles: Vec<String>,
    #[serde(rename = "requiredRoles")]
    pub required_roles: Vec<String>,
    pub datasets: Vec<Identity>,
    pub strategies: Vec<VersionedId>,
    pub normalization: VersionedId,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct PoliciesPayload {
    #[serde(rename = "schemaVersion")]
    pub schema_version: String,
    pub policies: Vec<Policy>,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct PayloadInfo {
    #[serde(rename = "schemaVersion")]
    pub schema_version: String,
    pub sha256: String,
    #[serde(rename = "datasetCount", skip_serializing_if = "Option::is_none")]
    pub dataset_count: Option<usize>,
    #[serde(rename = "policyCount", skip_serializing_if = "Option::is_none")]
    pub policy_count: Option<usize>,
}
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Counts {
    pub datasets: usize,
    pub policies: usize,
    #[serde(rename = "sourceRecords")]
    pub source_records: usize,
    #[serde(rename = "nameOccurrences")]
    pub name_occurrences: usize,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Manifest {
    #[serde(rename = "schemaVersion")]
    pub schema_version: String,
    pub identity: Identity,
    #[serde(rename = "semanticFingerprint")]
    pub semantic_fingerprint: String,
    #[serde(rename = "semanticFingerprintAlgorithm")]
    pub semantic_fingerprint_algorithm: String,
    #[serde(rename = "requiredSemanticCapabilities")]
    pub required_semantic_capabilities: Vec<Capability>,
    pub payloads: BTreeMap<String, PayloadInfo>,
    pub counts: Counts,
    #[serde(rename = "publicationProvenance")]
    pub publication_provenance: Provenance,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct RequestContext {
    #[serde(rename = "evaluatedAt")]
    pub evaluated_at: String,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Subject {
    pub id: String,
    #[serde(rename = "type")]
    pub subject_type: String,
    pub role: String,
    pub names: Vec<IdentityName>,
}
#[derive(Clone, Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Request {
    pub id: String,
    #[serde(rename = "sourceReference")]
    pub source_reference: String,
    pub context: RequestContext,
    pub purpose: String,
    pub policy: Identity,
    pub subjects: Vec<Subject>,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct EvaluationAttribution {
    pub kind: String,
    #[serde(rename = "requestId")]
    pub request_id: String,
    #[serde(rename = "evaluatedAt")]
    pub evaluated_at: String,
    pub policy: Identity,
    pub snapshot: SnapshotAttribution,
    pub engine: EngineIdentity,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotAttribution {
    pub id: String,
    pub version: String,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct EngineIdentity {
    pub name: String,
    pub version: String,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct UnavailableAttribution {
    pub kind: String,
    pub reason: String,
}
#[derive(Clone, Debug, Serialize)]
#[serde(untagged)]
pub enum Attribution {
    Evaluation(EvaluationAttribution),
    Unavailable(UnavailableAttribution),
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Evidence {
    #[serde(rename = "subjectName")]
    pub subject_name: IdentityName,
    #[serde(rename = "listedName")]
    pub listed_name: IdentityName,
    pub strategy: VersionedId,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Finding {
    #[serde(rename = "subjectId")]
    pub subject_id: String,
    #[serde(rename = "sourceIdentity")]
    pub source_identity: SourceIdentity,
    pub evidence: Vec<Evidence>,
}
#[derive(Clone, Debug, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Outcome {
    pub status: String,
    pub decision: String,
    pub attribution: Attribution,
    pub findings: Vec<Finding>,
}

#[derive(Clone)]
struct PreparedName {
    original: IdentityName,
    comparison: String,
}
#[derive(Clone)]
struct PreparedRecord {
    identity: SourceIdentity,
    names: Vec<PreparedName>,
}
#[derive(Clone)]
struct PreparedPolicy {
    policy: Policy,
    records: Vec<Arc<Vec<PreparedRecord>>>,
}
#[derive(Clone)]
pub struct PreparedSnapshot {
    pub reference: Reference,
    policies: HashMap<(String, String), PreparedPolicy>,
}

pub fn java_blank(value: &str) -> bool {
    value.is_empty() || value.chars().all(|c| matches!(c as u32, 0x0009..=0x000d | 0x001c..=0x0020 | 0x1680 | 0x2000..=0x2006 | 0x2008..=0x200a | 0x2028 | 0x2029 | 0x205f | 0x3000))
}
fn java_cmp(a: &str, b: &str) -> std::cmp::Ordering {
    a.encode_utf16().cmp(b.encode_utf16())
}
fn sha(bytes: &[u8]) -> String {
    format!("{:x}", Sha256::digest(bytes))
}
struct Fingerprint(Sha256);
impl Fingerprint {
    fn new() -> Self {
        Self(Sha256::new())
    }
    fn text(&mut self, value: &str) {
        self.int(value.len());
        self.0.update(value.as_bytes());
    }
    fn int(&mut self, value: usize) {
        self.0.update((value as i32).to_be_bytes());
    }
    fn finish(self) -> String {
        format!("{:x}", self.0.finalize())
    }
}
fn dataset_digest(data: &Dataset) -> String {
    let mut w = Fingerprint::new();
    w.text("screeninglab-canonical-sanctions-content-v1");
    w.int(data.records.len());
    for r in &data.records {
        w.text(&r.source_identity.authority);
        w.text(&r.source_identity.source);
        w.text(&r.source_identity.record_id);
        w.int(r.names.len());
        for n in &r.names {
            w.text(&n.value);
            w.text(&n.provenance.source);
            w.text(&n.provenance.record_reference);
            w.text(&n.provenance.attribute_reference);
        }
        w.int(r.designations.len());
        for d in &r.designations {
            w.text(&d.programme);
            w.text(&d.value);
        }
    }
    let content = w.finish();
    let mut w = Fingerprint::new();
    w.text("screeninglab-canonical-sanctions-semantic-v1");
    w.text(&data.identity.id);
    w.text(&data.identity.version);
    w.text(&content);
    w.finish()
}
fn policy_digest(p: &Policy) -> String {
    let mut w = Fingerprint::new();
    w.text("screeninglab-policy-v1");
    w.text(&p.identity.id);
    w.text(&p.identity.version);
    let mut roles = p.applicable_roles.clone();
    roles.sort_by(|a, b| java_cmp(a, b));
    w.int(roles.len());
    for x in roles {
        w.text(&x)
    }
    let mut roles = p.required_roles.clone();
    roles.sort_by(|a, b| java_cmp(a, b));
    w.int(roles.len());
    for x in roles {
        w.text(&x)
    }
    w.int(p.datasets.len());
    for x in &p.datasets {
        w.text(&x.id);
        w.text(&x.version)
    }
    let mut strategies = p.strategies.clone();
    strategies.sort_by(|a, b| java_cmp(&a.id, &b.id).then(java_cmp(&a.version, &b.version)));
    w.int(strategies.len());
    for x in strategies {
        w.text(&x.id);
        w.text(&x.version)
    }
    w.text(&p.normalization.id);
    w.text(&p.normalization.version);
    w.finish()
}

fn semantic_fingerprint(datasets: &[Dataset], policies: &[Policy]) -> Result<String, String> {
    let by_id: HashMap<_, _> = datasets
        .iter()
        .map(|dataset| {
            (
                (
                    dataset.identity.id.clone(),
                    dataset.identity.version.clone(),
                ),
                dataset,
            )
        })
        .collect();
    let mut keys = HashSet::new();
    for policy in policies {
        for dataset in &policy.datasets {
            keys.insert((
                dataset.id.clone(),
                dataset.version.clone(),
                policy.normalization.id.clone(),
            ));
        }
    }
    let mut dataset_digests = Vec::new();
    for (id, version, mode) in keys {
        let dataset = *by_id
            .get(&(id.clone(), version.clone()))
            .ok_or("dataset missing")?;
        dataset_digests.push((Identity { id, version }, dataset_digest(dataset), mode));
    }
    dataset_digests.sort_by(|a, b| {
        java_cmp(&a.0.id, &b.0.id)
            .then(java_cmp(&a.0.version, &b.0.version))
            .then(java_cmp(&a.2, &b.2))
    });
    let mut policy_digests: Vec<_> = policies
        .iter()
        .map(|p| (p.identity.clone(), policy_digest(p)))
        .collect();
    policy_digests
        .sort_by(|a, b| java_cmp(&a.0.id, &b.0.id).then(java_cmp(&a.0.version, &b.0.version)));
    let mut w = Fingerprint::new();
    w.text(FINGERPRINT_ALGORITHM);
    w.int(dataset_digests.len());
    for (id, digest, mode) in &dataset_digests {
        w.text(&id.id);
        w.text(&id.version);
        w.text(digest);
        w.text(mode);
        w.text("1");
    }
    w.int(policy_digests.len());
    for (id, digest) in &policy_digests {
        w.text(&id.id);
        w.text(&id.version);
        w.text(digest);
    }
    for (id, _, mode) in &dataset_digests {
        let dataset = *by_id
            .get(&(id.id.clone(), id.version.clone()))
            .ok_or("dataset missing")?;
        w.int(dataset.records.len());
        for record in &dataset.records {
            w.int(record.names.len());
            for name in &record.names {
                w.text(&normalize(&name.value, mode).ok_or("normalization failed")?);
            }
        }
    }
    Ok(w.finish())
}

pub fn prepare(
    reference: Reference,
    manifest_bytes: &[u8],
    dataset_bytes: &[u8],
    policy_bytes: &[u8],
) -> Result<PreparedSnapshot, String> {
    if sha(manifest_bytes) != reference.manifest_sha256 {
        return Err("manifest hash mismatch".into());
    }
    let manifest: Manifest =
        crate::wire::decode(manifest_bytes).map_err(|e| format!("invalid manifest: {e}"))?;
    let manifest_value: serde_json::Value =
        crate::wire::decode(manifest_bytes).map_err(|e| format!("invalid manifest: {e}"))?;
    let payloads = manifest_value
        .get("payloads")
        .and_then(serde_json::Value::as_object)
        .ok_or("manifest payloads must be an object")?;
    for (name, count_key) in [
        ("datasets.json", "datasetCount"),
        ("policies.json", "policyCount"),
    ] {
        let descriptor = payloads
            .get(name)
            .and_then(serde_json::Value::as_object)
            .ok_or("manifest payload descriptor must be an object")?;
        let expected = ["schemaVersion", "sha256", count_key];
        if descriptor.len() != expected.len()
            || expected.iter().any(|key| !descriptor.contains_key(*key))
        {
            return Err(format!("invalid {name} payload descriptor schema"));
        }
    }
    if manifest.schema_version != MANIFEST_SCHEMA
        || java_blank(&manifest.identity.id)
        || java_blank(&manifest.identity.version)
        || manifest.identity
            != (Identity {
                id: reference.id.clone(),
                version: reference.version.clone(),
            })
        || manifest.semantic_fingerprint_algorithm != FINGERPRINT_ALGORITHM
        || manifest.semantic_fingerprint != reference.semantic_fingerprint
        || java_blank(&manifest.publication_provenance.kind)
        || java_blank(&manifest.publication_provenance.source_reference)
    {
        return Err("manifest reference mismatch".into());
    }
    if manifest.payloads.len() != 2 {
        return Err("manifest payload set mismatch".into());
    }
    let di = manifest
        .payloads
        .get("datasets.json")
        .ok_or("datasets payload missing")?;
    let pi = manifest
        .payloads
        .get("policies.json")
        .ok_or("policies payload missing")?;
    if di.schema_version != DATASET_SCHEMA
        || di.sha256 != sha(dataset_bytes)
        || pi.schema_version != POLICY_SCHEMA
        || pi.sha256 != sha(policy_bytes)
    {
        return Err("artifact payload hash or schema mismatch".into());
    }
    let datasets: DatasetsPayload =
        crate::wire::decode(dataset_bytes).map_err(|e| format!("invalid datasets: {e}"))?;
    let policies: PoliciesPayload =
        crate::wire::decode(policy_bytes).map_err(|e| format!("invalid policies: {e}"))?;
    if datasets.schema_version != DATASET_SCHEMA
        || policies.schema_version != POLICY_SCHEMA
        || policies.policies.is_empty()
        || policies.policies.len() > 16
    {
        return Err("unsupported artifact schema or policy count".into());
    }
    let mut by_id = HashMap::new();
    let mut records = 0;
    let mut names = 0;
    for d in &datasets.datasets {
        if java_blank(&d.identity.id)
            || java_blank(&d.identity.version)
            || by_id
                .insert((d.identity.id.clone(), d.identity.version.clone()), d)
                .is_some()
        {
            return Err("invalid or duplicate dataset identity".into());
        }
        let mut sources = HashSet::new();
        for r in &d.records {
            if java_blank(&r.source_identity.authority)
                || java_blank(&r.source_identity.source)
                || java_blank(&r.source_identity.record_id)
                || !sources.insert((
                    r.source_identity.authority.clone(),
                    r.source_identity.source.clone(),
                    r.source_identity.record_id.clone(),
                ))
            {
                return Err("invalid or duplicate source identity".into());
            }
            for n in &r.names {
                if java_blank(&n.value)
                    || java_blank(&n.provenance.source)
                    || java_blank(&n.provenance.record_reference)
                    || java_blank(&n.provenance.attribute_reference)
                {
                    return Err("invalid listed name".into());
                }
            }
            for x in &r.designations {
                if java_blank(&x.programme) || java_blank(&x.value) {
                    return Err("invalid designation".into());
                }
            }
            records += 1;
            names += r.names.len();
        }
    }
    if manifest.counts
        != (Counts {
            datasets: datasets.datasets.len(),
            policies: policies.policies.len(),
            source_records: records,
            name_occurrences: names,
        })
        || di.dataset_count != Some(datasets.datasets.len())
        || pi.policy_count != Some(policies.policies.len())
    {
        return Err("manifest counts mismatch".into());
    }
    let mut policy_map = HashMap::new();
    let mut prepared_keys = HashSet::new();
    let mut prepared_datasets: HashMap<(String, String, String), Arc<Vec<PreparedRecord>>> =
        HashMap::new();
    let mut prepared_name_count = 0usize;
    let mut actual_capabilities = std::collections::BTreeSet::new();
    for p in &policies.policies {
        if java_blank(&p.identity.id)
            || java_blank(&p.identity.version)
            || p.applicable_roles.is_empty()
            || p.datasets.is_empty()
            || p.strategies.is_empty()
            || policy_map.contains_key(&(p.identity.id.clone(), p.identity.version.clone()))
        {
            return Err("invalid or duplicate policy".into());
        }
        let app: HashSet<_> = p.applicable_roles.iter().collect();
        if app.len() != p.applicable_roles.len()
            || p.applicable_roles.iter().any(|r| java_blank(r))
            || p.required_roles.iter().collect::<HashSet<_>>().len() != p.required_roles.len()
            || p.required_roles.iter().any(|r| java_blank(r))
            || p.required_roles.iter().any(|r| !app.contains(r))
        {
            return Err("invalid policy roles".into());
        }
        if p.strategies.iter().collect::<HashSet<_>>().len() != p.strategies.len() {
            return Err("duplicate strategy identifier".into());
        }
        if p.strategies
            .iter()
            .any(|s| s.id != "EXACT_NAME" || s.version != "1")
            || p.normalization.version != "1"
            || !matches!(p.normalization.id.as_str(), "IDENTITY" | "NFC_LOWER_ROOT")
        {
            return Err("unsupported semantic capability".into());
        }
        let mut selected = HashSet::new();
        let mut groups = Vec::new();
        let mut seen_datasets = HashSet::new();
        for id in &p.datasets {
            if !seen_datasets.insert((id.id.clone(), id.version.clone())) {
                return Err("duplicate dataset reference".into());
            }
            let d = *by_id
                .get(&(id.id.clone(), id.version.clone()))
                .ok_or("unknown dataset reference")?;
            let prepared_key = (
                id.id.clone(),
                id.version.clone(),
                p.normalization.id.clone(),
            );
            if prepared_keys.insert(prepared_key.clone()) {
                for record in &d.records {
                    prepared_name_count =
                        add_prepared_name_count(prepared_name_count, record.names.len())
                            .map_err(str::to_owned)?;
                }
            }
            for r in &d.records {
                let key = (
                    r.source_identity.authority.clone(),
                    r.source_identity.source.clone(),
                    r.source_identity.record_id.clone(),
                );
                if !selected.insert(key) {
                    return Err("selected source identities overlap".into());
                }
                if r.names.is_empty() {
                    return Err("selected record has no names".into());
                }
                if p.normalization.id == "NFC_LOWER_ROOT"
                    && r.names.iter().any(|n| !permitted_listed_name(&n.value))
                {
                    return Err("incompatible NFC listed-name repertoire".into());
                }
            }
            let group = if let Some(group) = prepared_datasets.get(&prepared_key) {
                Arc::clone(group)
            } else {
                let mut group = Vec::with_capacity(d.records.len());
                for r in &d.records {
                    let mut pn = Vec::with_capacity(r.names.len());
                    for n in &r.names {
                        pn.push(PreparedName {
                            original: n.clone(),
                            comparison: normalize(&n.value, &p.normalization.id)
                                .ok_or("unsupported normalization")?,
                        })
                    }
                    group.push(PreparedRecord {
                        identity: r.source_identity.clone(),
                        names: pn,
                    });
                }
                let group = Arc::new(group);
                prepared_datasets.insert(prepared_key, Arc::clone(&group));
                group
            };
            groups.push(group);
            actual_capabilities.insert((
                "matching-strategy".to_owned(),
                "EXACT_NAME".to_owned(),
                "1".to_owned(),
            ));
            actual_capabilities.insert((
                "normalization".to_owned(),
                p.normalization.id.clone(),
                p.normalization.version.clone(),
            ));
        }
        policy_map.insert(
            (p.identity.id.clone(), p.identity.version.clone()),
            PreparedPolicy {
                policy: p.clone(),
                records: groups,
            },
        );
    }
    let mut declared_capabilities = std::collections::BTreeSet::new();
    for capability in &manifest.required_semantic_capabilities {
        let value = (
            capability.kind.clone(),
            capability.id.clone(),
            capability.version.clone(),
        );
        if java_blank(&value.0) || java_blank(&value.1) || java_blank(&value.2) {
            return Err("blank semantic capability".into());
        }
        if !matches!(value.0.as_str(), "matching-strategy" | "normalization")
            || (value.0 == "matching-strategy" && value.1 != "EXACT_NAME")
            || (value.0 == "normalization"
                && !matches!(value.1.as_str(), "IDENTITY" | "NFC_LOWER_ROOT"))
            || value.2 != "1"
        {
            return Err("unsupported semantic capability".into());
        }
        if !declared_capabilities.insert(value) {
            return Err("duplicate semantic capability".into());
        }
    }
    if declared_capabilities != actual_capabilities {
        return Err("declared semantic capabilities do not match policy requirements".into());
    }
    if semantic_fingerprint(&datasets.datasets, &policies.policies)?
        != reference.semantic_fingerprint
    {
        return Err("semantic fingerprint mismatch".into());
    }
    Ok(PreparedSnapshot {
        reference,
        policies: policy_map,
    })
}

impl PreparedSnapshot {
    pub fn selected_subject_count(&self, request: &Request) -> usize {
        self.policies
            .get(&(request.policy.id.clone(), request.policy.version.clone()))
            .map(|p| {
                request
                    .subjects
                    .iter()
                    .filter(|s| p.policy.applicable_roles.contains(&s.role))
                    .count()
            })
            .unwrap_or(0)
    }
    pub fn evaluate(&self, request: &Request) -> Result<(Outcome, Option<String>), String> {
        let Some(p) = self
            .policies
            .get(&(request.policy.id.clone(), request.policy.version.clone()))
        else {
            return Ok((
                Outcome {
                    status: "REJECTED".into(),
                    decision: "UNDETERMINED".into(),
                    attribution: Attribution::Unavailable(UnavailableAttribution {
                        kind: "unavailable".into(),
                        reason: format!(
                            "unknown policy reference {}:{}",
                            request.policy.id, request.policy.version
                        ),
                    }),
                    findings: vec![],
                },
                Some("UNKNOWN_POLICY".into()),
            ));
        };
        let mut ids = HashSet::new();
        if request.subjects.iter().any(|s| !ids.insert(&s.id)) {
            return Ok((
                Outcome {
                    status: "REJECTED".into(),
                    decision: "UNDETERMINED".into(),
                    attribution: Attribution::Unavailable(UnavailableAttribution {
                        kind: "unavailable".into(),
                        reason: "duplicate subject identifiers make attribution ambiguous".into(),
                    }),
                    findings: vec![],
                },
                Some("DUPLICATE_SUBJECT_ID".into()),
            ));
        }
        let attribution = Attribution::Evaluation(EvaluationAttribution {
            kind: "evaluation".into(),
            request_id: request.id.clone(),
            evaluated_at: request.context.evaluated_at.clone(),
            policy: request.policy.clone(),
            snapshot: SnapshotAttribution {
                id: self.reference.id.clone(),
                version: self.reference.version.clone(),
            },
            engine: EngineIdentity {
                name: ENGINE_NAME.into(),
                version: ENGINE_VERSION.into(),
            },
        });
        let selected: Vec<_> = request
            .subjects
            .iter()
            .filter(|s| p.policy.applicable_roles.contains(&s.role))
            .collect();
        let mut complete = !selected.is_empty();
        let mut covered = HashSet::new();
        let mut normalized = Vec::new();
        for s in &selected {
            let ns: Vec<_> = s
                .names
                .iter()
                .filter(|n| !java_blank(&n.value))
                .filter_map(|n| normalize(&n.value, &p.policy.normalization.id).map(|v| (n, v)))
                .filter(|(_, v)| !java_blank(v))
                .collect();
            if ns.is_empty() {
                complete = false
            } else {
                covered.insert(s.role.as_str());
            }
            normalized.push((s, ns));
        }
        if p.policy
            .required_roles
            .iter()
            .any(|r| !covered.contains(r.as_str()))
        {
            complete = false
        }
        let mut findings = Vec::new();
        let mut used = 1024usize
            .checked_add(
                request.id.len()
                    + request.context.evaluated_at.len()
                    + request.policy.id.len()
                    + request.policy.version.len()
                    + self.reference.id.len()
                    + self.reference.version.len()
                    + ENGINE_NAME.len()
                    + ENGINE_VERSION.len(),
            )
            .ok_or("outcome size overflow")?;
        if used > MAX_RESULT_BYTES {
            return Err("insufficient resources: outcome exceeds result budget".into());
        }
        for (subject, names) in normalized {
            for group in &p.records {
                for record in group.iter() {
                    let mut evidence = Vec::new();
                    for (req, cmp) in &names {
                        for listed in &record.names {
                            if **cmp == listed.comparison {
                                let pair_size = 512
                                    + 6 * (req.value.len()
                                        + req.provenance.source.len()
                                        + req.provenance.record_reference.len()
                                        + req.provenance.attribute_reference.len()
                                        + listed.original.value.len()
                                        + listed.original.provenance.source.len()
                                        + listed.original.provenance.record_reference.len()
                                        + listed.original.provenance.attribute_reference.len());
                                used =
                                    used.checked_add(pair_size).ok_or("outcome size overflow")?;
                                if used > MAX_RESULT_BYTES {
                                    return Err(
                                        "insufficient resources: outcome exceeds result budget"
                                            .into(),
                                    );
                                }
                                evidence.push(Evidence {
                                    subject_name: (*req).clone(),
                                    listed_name: listed.original.clone(),
                                    strategy: VersionedId {
                                        id: "EXACT_NAME".into(),
                                        version: "1".into(),
                                    },
                                })
                            }
                        }
                    }
                    if !evidence.is_empty() {
                        let finding_size = 256usize
                            .checked_add(
                                subject.id.len()
                                    + record.identity.authority.len()
                                    + record.identity.source.len()
                                    + record.identity.record_id.len(),
                            )
                            .ok_or("outcome size overflow")?;
                        used = used
                            .checked_add(finding_size)
                            .ok_or("outcome size overflow")?;
                        if used > MAX_RESULT_BYTES {
                            return Err(
                                "insufficient resources: outcome exceeds result budget".into()
                            );
                        }
                        findings.push(Finding {
                            subject_id: subject.id.clone(),
                            source_identity: record.identity.clone(),
                            evidence,
                        })
                    }
                }
            }
        }
        let (status, decision) = if !complete {
            ("INCOMPLETE", "UNDETERMINED")
        } else if findings.is_empty() {
            ("COMPLETED", "NO_FINDING")
        } else {
            ("COMPLETED", "MATCH")
        };
        Ok((
            Outcome {
                status: status.into(),
                decision: decision.into(),
                attribution,
                findings,
            },
            None,
        ))
    }
}

pub fn prepare_fixture(
    snapshot_id: String,
    snapshot_version: String,
    expected_fingerprint: &str,
    dataset_bytes: &[u8],
    policy_bytes: &[u8],
    source_reference: String,
) -> Result<PreparedSnapshot, String> {
    let datasets: DatasetsPayload =
        crate::wire::decode(dataset_bytes).map_err(|e| e.to_string())?;
    let policies: PoliciesPayload = crate::wire::decode(policy_bytes).map_err(|e| e.to_string())?;
    let mut by_id = HashMap::new();
    for d in &datasets.datasets {
        by_id.insert((d.identity.id.clone(), d.identity.version.clone()), d);
    }
    let mut keys = HashSet::new();
    let mut policy_digests = Vec::new();
    for p in &policies.policies {
        for id in &p.datasets {
            keys.insert((
                id.id.clone(),
                id.version.clone(),
                p.normalization.id.clone(),
            ));
        }
        policy_digests.push((p.identity.clone(), policy_digest(p)));
    }
    let mut dataset_digests = Vec::new();
    for (id, version, mode) in &keys {
        let d = *by_id
            .get(&(id.clone(), version.clone()))
            .ok_or("fixture policy references unknown dataset")?;
        dataset_digests.push((
            Identity {
                id: id.clone(),
                version: version.clone(),
            },
            dataset_digest(d),
            mode.clone(),
        ));
    }
    dataset_digests.sort_by(|a, b| {
        java_cmp(&a.0.id, &b.0.id)
            .then(java_cmp(&a.0.version, &b.0.version))
            .then(java_cmp(&a.2, &b.2))
    });
    policy_digests
        .sort_by(|a, b| java_cmp(&a.0.id, &b.0.id).then(java_cmp(&a.0.version, &b.0.version)));
    let mut w = Fingerprint::new();
    w.text(FINGERPRINT_ALGORITHM);
    w.int(dataset_digests.len());
    for (id, digest, mode) in &dataset_digests {
        w.text(&id.id);
        w.text(&id.version);
        w.text(digest);
        w.text(mode);
        w.text("1")
    }
    w.int(policy_digests.len());
    for (id, digest) in &policy_digests {
        w.text(&id.id);
        w.text(&id.version);
        w.text(digest)
    }
    for (id, _, mode) in &dataset_digests {
        let d = *by_id
            .get(&(id.id.clone(), id.version.clone()))
            .ok_or("fixture dataset missing")?;
        w.int(d.records.len());
        for r in &d.records {
            w.int(r.names.len());
            for n in &r.names {
                w.text(&normalize(&n.value, mode).ok_or("unsupported normalization")?)
            }
        }
    }
    let fingerprint = w.finish();
    if fingerprint != expected_fingerprint {
        return Err("fixture semantic fingerprint mismatch".into());
    }
    let mut capabilities = HashSet::new();
    for p in &policies.policies {
        capabilities.insert(Capability {
            kind: "matching-strategy".into(),
            id: "EXACT_NAME".into(),
            version: "1".into(),
        });
        capabilities.insert(Capability {
            kind: "normalization".into(),
            id: p.normalization.id.clone(),
            version: p.normalization.version.clone(),
        });
    }
    let mut capabilities: Vec<_> = capabilities.into_iter().collect();
    capabilities.sort_by(|a, b| {
        java_cmp(&a.kind, &b.kind)
            .then(java_cmp(&a.id, &b.id))
            .then(java_cmp(&a.version, &b.version))
    });
    let records: usize = datasets.datasets.iter().map(|d| d.records.len()).sum();
    let names: usize = datasets
        .datasets
        .iter()
        .flat_map(|d| &d.records)
        .map(|r| r.names.len())
        .sum();
    let identity = Identity {
        id: snapshot_id,
        version: snapshot_version,
    };
    let manifest = Manifest {
        schema_version: MANIFEST_SCHEMA.into(),
        identity: identity.clone(),
        semantic_fingerprint: fingerprint.clone(),
        semantic_fingerprint_algorithm: FINGERPRINT_ALGORITHM.into(),
        required_semantic_capabilities: capabilities,
        payloads: BTreeMap::from([
            (
                "datasets.json".into(),
                PayloadInfo {
                    schema_version: DATASET_SCHEMA.into(),
                    sha256: sha(dataset_bytes),
                    dataset_count: Some(datasets.datasets.len()),
                    policy_count: None,
                },
            ),
            (
                "policies.json".into(),
                PayloadInfo {
                    schema_version: POLICY_SCHEMA.into(),
                    sha256: sha(policy_bytes),
                    dataset_count: None,
                    policy_count: Some(policies.policies.len()),
                },
            ),
        ]),
        counts: Counts {
            datasets: datasets.datasets.len(),
            policies: policies.policies.len(),
            source_records: records,
            name_occurrences: names,
        },
        publication_provenance: Provenance {
            kind: "benchmark-fixture".into(),
            source_reference,
        },
    };
    let manifest_bytes = serde_json::to_vec(&manifest).map_err(|e| e.to_string())?;
    let reference = Reference {
        id: identity.id,
        version: identity.version,
        semantic_fingerprint: fingerprint,
        manifest_sha256: sha(&manifest_bytes),
    };
    prepare(reference, &manifest_bytes, dataset_bytes, policy_bytes)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn bundle_values() -> (serde_json::Value, serde_json::Value, serde_json::Value) {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../contracts/control-set/examples/handcrafted-v1");
        let manifest =
            serde_json::from_slice(&std::fs::read(root.join("manifest.json")).unwrap()).unwrap();
        let datasets =
            serde_json::from_slice(&std::fs::read(root.join("datasets.json")).unwrap()).unwrap();
        let policies =
            serde_json::from_slice(&std::fs::read(root.join("policies.json")).unwrap()).unwrap();
        (manifest, datasets, policies)
    }

    fn attempt_bundle(
        mut manifest: serde_json::Value,
        datasets: Vec<u8>,
        policies: Vec<u8>,
    ) -> Result<PreparedSnapshot, String> {
        manifest["payloads"]["datasets.json"]["sha256"] = sha(&datasets).into();
        manifest["payloads"]["policies.json"]["sha256"] = sha(&policies).into();
        let manifest_bytes = serde_json::to_vec(&manifest).unwrap();
        let reference = Reference {
            id: manifest["identity"]["id"].as_str().unwrap().into(),
            version: manifest["identity"]["version"].as_str().unwrap().into(),
            semantic_fingerprint: manifest["semanticFingerprint"].as_str().unwrap().into(),
            manifest_sha256: sha(&manifest_bytes),
        };
        prepare(reference, &manifest_bytes, &datasets, &policies)
    }

    fn json_bytes(value: &serde_json::Value) -> Vec<u8> {
        serde_json::to_vec(value).unwrap()
    }

    #[test]
    fn handcrafted_artifacts_reproduce_m1_fingerprint() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../contracts/control-set/examples/handcrafted-v1");
        let manifest_bytes = std::fs::read(root.join("manifest.json")).unwrap();
        let dataset_bytes = std::fs::read(root.join("datasets.json")).unwrap();
        let policy_bytes = std::fs::read(root.join("policies.json")).unwrap();
        let manifest: Manifest = serde_json::from_slice(&manifest_bytes).unwrap();
        let reference = Reference {
            id: manifest.identity.id.clone(),
            version: manifest.identity.version.clone(),
            semantic_fingerprint: manifest.semantic_fingerprint.clone(),
            manifest_sha256: sha(&manifest_bytes),
        };
        let snapshot = prepare(reference, &manifest_bytes, &dataset_bytes, &policy_bytes).unwrap();
        assert_eq!(
            snapshot.reference.semantic_fingerprint,
            "f03bce59b589e0169b710e40a3d3e66fa73829b76b4e36ca3c15bbf4282d021b"
        );
        assert!(java_blank("\u{2003}\u{3000}"));
        assert!(!java_blank("\u{00a0}"));
    }

    #[test]
    fn validates_declared_capabilities_against_policy_requirements() {
        let (mut manifest, datasets, policies) = bundle_values();
        manifest["requiredSemanticCapabilities"][0]["id"] = "UNSUPPORTED".into();
        assert!(attempt_bundle(manifest, json_bytes(&datasets), json_bytes(&policies)).is_err());

        let (mut manifest, datasets, policies) = bundle_values();
        let capability = manifest["requiredSemanticCapabilities"][0].clone();
        manifest["requiredSemanticCapabilities"]
            .as_array_mut()
            .unwrap()
            .push(capability);
        assert!(attempt_bundle(manifest, json_bytes(&datasets), json_bytes(&policies)).is_err());
    }

    #[test]
    fn rejects_duplicate_required_roles_and_strategies_with_matching_payload_hashes() {
        let (manifest, datasets, mut policies) = bundle_values();
        let role = policies["policies"][0]["requiredRoles"][0].clone();
        policies["policies"][0]["requiredRoles"]
            .as_array_mut()
            .unwrap()
            .push(role);
        assert!(
            attempt_bundle(
                manifest.clone(),
                json_bytes(&datasets),
                json_bytes(&policies)
            )
            .is_err()
        );

        let (manifest, datasets, mut policies) = bundle_values();
        let strategy = policies["policies"][0]["strategies"][0].clone();
        policies["policies"][0]["strategies"]
            .as_array_mut()
            .unwrap()
            .push(strategy);
        assert!(attempt_bundle(manifest, json_bytes(&datasets), json_bytes(&policies)).is_err());
    }

    #[test]
    fn strict_artifact_decode_rejects_duplicate_members_even_with_matching_hashes() {
        let (manifest, datasets, policies) = bundle_values();
        let policies_json = String::from_utf8(json_bytes(&policies)).unwrap();
        let duplicate = policies_json.replacen(
            "\"schemaVersion\":",
            "\"schemaVersion\":\"screeninglab-fixture-policies-v1\",\"schemaVersion\":",
            1,
        );
        assert!(attempt_bundle(manifest, json_bytes(&datasets), duplicate.into_bytes()).is_err());
    }

    #[test]
    fn prepared_name_limit_accepts_boundary_and_rejects_overflow_and_excess() {
        assert_eq!(add_prepared_name_count(1_999_999, 1), Ok(2_000_000));
        assert_eq!(
            add_prepared_name_count(2_000_000, 1),
            Err("prepared-name count exceeds limit")
        );
        assert_eq!(
            add_prepared_name_count(usize::MAX, 1),
            Err("prepared-name count overflow")
        );
    }

    #[test]
    fn rejects_foreign_payload_count_members_including_null_with_recomputed_hashes() {
        for (descriptor_name, foreign_key) in [
            ("datasets.json", "policyCount"),
            ("policies.json", "datasetCount"),
        ] {
            for value in [serde_json::Value::Null, serde_json::json!(0)] {
                let (mut manifest, datasets, policies) = bundle_values();
                manifest["payloads"][descriptor_name][foreign_key] = value;
                assert!(
                    attempt_bundle(manifest, json_bytes(&datasets), json_bytes(&policies)).is_err()
                );
            }
        }
    }

    #[test]
    fn policies_share_prepared_dataset_storage_for_same_normalization() {
        let (mut manifest, datasets, mut policies) = bundle_values();
        let mut duplicate = policies["policies"][0].clone();
        duplicate["identity"]["id"] = "fixture-identity-copy".into();
        policies["policies"].as_array_mut().unwrap().push(duplicate);
        manifest["counts"]["policies"] = 3.into();
        manifest["payloads"]["policies.json"]["policyCount"] = 3.into();
        manifest["semanticFingerprint"] = semantic_fingerprint(
            &serde_json::from_value::<DatasetsPayload>(datasets.clone())
                .unwrap()
                .datasets,
            &serde_json::from_value::<PoliciesPayload>(policies.clone())
                .unwrap()
                .policies,
        )
        .unwrap()
        .into();
        let prepared =
            attempt_bundle(manifest, json_bytes(&datasets), json_bytes(&policies)).unwrap();
        let first = &prepared.policies[&(String::from("fixture-identity"), String::from("1"))];
        let third = &prepared.policies[&(String::from("fixture-identity-copy"), String::from("1"))];
        assert!(Arc::ptr_eq(&first.records[0], &third.records[0]));
        let unique_physical_groups: HashSet<_> = prepared
            .policies
            .values()
            .flat_map(|policy| {
                policy
                    .records
                    .iter()
                    .map(|records| Arc::as_ptr(records) as usize)
            })
            .collect();
        assert_eq!(prepared.policies.len(), 3);
        assert_eq!(unique_physical_groups.len(), 2);
    }
}
