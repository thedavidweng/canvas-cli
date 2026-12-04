# canvas-cli

Go/Cobra CLI exposing Canvas LMS workflows through stable JSON and guarded mutations.

- Toolchain and checks: Go/Cobra with `mise`; run `mise run gate` before every push (`hk.pkl` enforces this on `pre-push`). CI runs `mise run check` and `workflow-lint`.
- Standards baseline: `thedavidweng/home` (`docs/standards.md`).
- The canonical agent entry point is this `AGENTS.md`; do not add IDE-specific instruction copies (`CLAUDE.md`, `GEMINI.md`, `.cursorrules`, `.windsurfrules`, `.clinerules`). CI enforces this rule.
- Domain vocabulary: [GLOSSARY.md](GLOSSARY.md).
- Read task-specific guides:
  - [Engineering and contract docs](docs/agents/engineering.md).
  - [Testing](docs/agents/testing.md).
  - [ADRs and issue workflow](docs/agents/workflow.md).
