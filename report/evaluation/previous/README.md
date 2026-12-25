# MEVless protocol measurements

From repository root with Go 1.26.2 on Apple M1 Max (darwin/arm64), base
revision d49230a plus evaluation_test.go. The experiment is opt-in. Use an
empty output directory to preserve the original data. Example to regenerate
in place (overwrites CSV and tables):

    MEVLESS_REPORT=report/evaluation go test -run '^TestPaperEvaluation$' -v -count=1 -timeout 15m .
    ./report/evaluation/generate.sh
    cd report/evaluation && tectonic tables.tex

Use the four table fragments individually in LaTeX. No external table package
is required. The standalone wrapper uses geometry.

- costs.csv: nanoseconds, repetition 0 is warm-up per size. Ten timed runs
  per size in rotated order. Local elapsed time for one batch across its
  lifecycle. Order includes fee sorting, signature checks and locking.
  Resolve includes lookup, reveal authentication, key check, AES-GCM open,
  digest and readiness scan. Log includes capacity checks, receipts and
  settlement. Excludes client generation, networking, consensus and VM work.
  The gas and entry limits are sized to fit the tested batch.
- communication.csv: sizes of standalone signed Go JSON objects, ten fresh
  samples at each size. Same sender, reference (1,0), fees and nonce. CR is
  a size-only comparator with SHA-256(salt || payload), 32-byte salt and
  Ed25519 signatures. It is not a reproduction of a specific publication.
  The JSON encoding of fixed arrays differs from byte slices. These are
  encoding-specific message sizes, not full network traffic or a lower bound.
- blocks.csv: deterministic single-chain scheduling experiment using the
  actual order, resolve and execute paths. Each configuration runs 216
  heights with 36 warm-up and 180 measured. Finality delay 1; reveals at
  ordering height + 2. Gas capacity 1024, authorization 2 per entry,
  actual cost 1. Demand is always sufficient to fill a newly admitted batch.
  seq waits for expiry height and orders again the following block. pipe
  permits overlap but waits for expiry height. full also enables immediate
  readiness. The window includes its final block. Mean latency weights
  executed transactions, omitting mempool wait and subsequent finality.
  Rates count executions at measured heights only; no drain. No network,
  offline clients or independent variation in key arrival. These ideal
  results are conditional on that schedule, not measurements of chain TPS.
