# ScreeningLab — Agent instructions



## Purpose

ScreeningLab is an experimental platform for developing and comparing interchangeable SWIFT sanctions-screening implementations. Its target architecture has six logical component types, defined in `docs/architecture/target-architecture.md`; the existing Java 27 application remains the executable M1 reference baseline. Architecture and milestone specifications are agreed before implementation. Codex implements and verifies the agreed scope; architectural decisions remain subject to human approval.

## Engineering principles

- Preserve the M1 Java 27/Maven Wrapper baseline and do not silently substitute its JDK or enable preview features. Future components may use independently selected native toolchains only when their approved milestone authorizes them; report the actual toolchain and verification commands.
- Keep the data plane independent of synchronous control plane dependencies. Preserve logical separation without introducing physical separation prematurely.
- Keep component contracts language-independent and versioned. Share semantic contracts and portable artifacts, not implementation-specific runtime representations.
- Keep ownership explicit: the Lab Instance Manager owns experiment lifecycle, Screening Nodes own execution and private preparation, the Control-set Repository owns logical publication, and data fabrics own their datasets. Independent expected outcomes and synthetic identity truth remain outside Screening Node inputs.
- Give each implemented component ownership of its native build and test workflow. Shared contract consumers must not depend on Java classes or a root cross-language build system.
- Keep the benchmark protocol under `specifications/` authoritative; `contracts/benchmark/` references it instead of copying it.
- Prefer simple, measurable designs, bounded resource consumption and reproducible screening decisions.
- Do not introduce frameworks, dependencies, modules or infrastructure without a demonstrated need and approval where they change the agreed architecture.
- Use synthetic or approved public test data; never commit real payment data, credentials or secrets.
- Treat milestone specifications and accepted ADRs as authoritative. Raise conflicts rather than silently resolving them.

## Engineering philosophy

ScreeningLab favors pragmatic, data-oriented implementations influenced by the design philosophies of Go and Clojure, particularly the distinction between simplicity and ease.

- Prefer simplicity over convenience and familiarity.
- Separate data, behaviour, identity and state.
- Prefer immutable domain values and explicit state transitions.
- Favour a functional core with an imperative shell.
- Prefer composition over inheritance.
- Prefer concrete implementations until an abstraction has a demonstrated purpose.
- Keep interfaces small and introduce them at meaningful substitution boundaries.
- Make dependencies, control flow, resource ownership and computational costs explicit.
- Avoid speculative generalisation, unnecessary indirection and framework-driven architecture.
- Permit controlled local mutation where it improves clarity or performance without compromising externally observable semantics.
- Optimise based on reproducible evidence, not assumptions.
- Use each component language's ordinary standard-library facilities wherever sufficient.

Do not mechanically apply design patterns or SOLID principles. Evaluate design choices against the actual requirements and architectural invariants of ScreeningLab.

The objective is simple, understandable, predictable and measurable software, not architectural ceremony. The M2 target architecture defines boundaries and contracts; it does not authorize service skeletons, physical restructuring or functionality without a milestone scope.

## Milestone lifecycle

### 1. Prepare

- Read this file, the milestone specification, relevant architecture documents and ADRs.
- Inspect repository status, existing implementation and baseline tests.
- Identify scope, non-goals, acceptance criteria, dependencies and risks. If the specification is missing or materially ambiguous, stop and request clarification.
- Present a concise implementation plan before editing. A supplied, approved milestone specification authorises implementation within its scope; it does not authorise unrelated changes.

### 2. Isolate work

- Use a dedicated branch `milestone/<id>-<short-name>` and, where practical, a dedicated Git worktree. Start from the agreed integration baseline (normally `main`).
- Check existing branches and worktrees before creating new ones. Never overwrite, discard or revert unrelated user changes.
- Do not commit directly to `main`, force-push, or merge without explicit approval. If isolation is blocked, report the blocker.

### 3. Implement

- Implement only the agreed milestone. Keep changes small, cohesive and reviewable.
- Add or update tests alongside behaviour changes, including relevant failure paths and boundary conditions.
- Update documentation affected by the implementation. Propose ADRs for material architectural decisions; do not mark them accepted without approval.
- Avoid unrelated refactoring. Record discovered improvements as follow-up items.
- For performance-sensitive changes, define reproducible experiments and distinguish measured results from hypotheses. Do not claim performance improvements without evidence.

### 4. Verify

Run the toolchain and verification commands from the component project that owns the implementation. For the M1 Java reference project:

```sh
cd screening-nodes/java
java -version
./mvnw --version
./mvnw clean verify
```

The root `./mvnw` is only a compatibility forwarder to the Java project. Do not treat it as a root Maven reactor or cross-component build.

Run any additional milestone-specific acceptance checks, smoke tests or benchmarks. Inspect the final diff and repository status. Report actual commands and outcomes, including failures, skipped checks and environmental limitations. Never claim an unexecuted check passed.

### 5. Self-review

Review the complete milestone diff against its specification and accepted ADRs. Check correctness, regression risk, test quality, maintainability, security, dependency changes and scope compliance. Where applicable, examine concurrency, determinism, resource bounds, latency and snapshot consistency.

Classify findings as blocking, non-blocking or follow-up. Fix blocking findings within scope and rerun affected checks. Escalate unresolved blockers or architectural deviations. Self-review does not replace independent review.

### 6. Handoff for independent review

Commit the verified milestone to its dedicated branch using a descriptive commit message. Provide the review report below, including branch and commit SHA. Do not merge yet. The architecture owner reviews the implementation, evidence and any proposed decisions. Address review findings on the same branch and repeat verification and handoff as necessary.

### 7. Close

Only after explicit approval, merge using the agreed Git strategy, if authorised to do so. Check for integration conflicts; never silently resolve architectural conflicts. Verify the integrated result with `./mvnw clean verify` and relevant acceptance checks. Report the resulting commit and integration status. Do not delete the worktree or branch until integration is verified and cleanup is authorised. Do not start the next milestone automatically.

## Required milestone specification

Store specifications in `docs/milestones/<id>-<short-name>.md`.

Each specification should contain:

- Identifier, title and objective
- Scope and explicit non-goals
- Relevant architectural constraints and dependencies
- Acceptance criteria and verification method
- Open questions and decisions requiring approval

## Required milestone review report

Persist the report in `docs/reviews/<id>-<short-name>.md` and provide a concise summary in the Codex handoff. Create the directory when first needed. The handoff must identify the final reviewed commit SHA; the report itself may identify the implementation commit to avoid self-referential hashes.

Use the following structure for every milestone:

```markdown
# <Milestone ID> — <Title>

Status: Ready for review / Blocked / Changes requested / Accepted / Integrated
Branch: <branch>
Implementation commit: <SHA or not committed>

## Summary
- What was implemented and why.

## Acceptance criteria
| Criterion | Pass / Fail / Not verified | Evidence |
|-----------|----------------------------|----------|

## Verification
| Command or check | Outcome | Notes |
|------------------|---------|-------|

## Architecture and decisions
- Compliance with relevant principles and ADRs.
- Proposed decisions, deviations and assumptions.

## Review findings
- Blocking findings, non-blocking findings and follow-up items.
- Explicitly state when no findings were identified.

## Risks and limitations
- Known defects, missing coverage and environmental blockers.

## Review request
- Specific questions or decisions for the architecture owner.
- Merge readiness and remaining conditions.
```

Use `Ready for review` only when all required acceptance criteria are verified and no blocking findings remain. Only the architecture owner can approve acceptance. Record acceptance and integration separately; passing tests alone does not close a milestone.

## Definition of done

A milestone is done when its agreed scope is implemented, acceptance criteria are evidenced, documentation is current, blocking findings are resolved, independent review is approved, and the authorised integration is verified. Implementation complete and milestone done are distinct states.
