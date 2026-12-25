# MEVless protocol measurements

Table 1 was rerun separately on Apple M1 Max, Go 1.26.2. Tables 2–4 reuse
the prior measurements. All four tables are compiled by tables.tex.
From the repo root, rerun Table 1 and rebuild the report with:

    MEVLESS_REPORT=report/evaluation go test -run '^TestRevelationCosts$' -count=1 -v .
    ./report/evaluation/generate.sh
    cd report/evaluation && tectonic tables.tex

revelation.csv records elapsed nanoseconds per batch. Verification sums
Ed25519 verification of the signed revelation (including message construction)
and SHA-256 key commitment comparison. Decryption includes per-key AES-GCM
initialization, associated data construction, authenticated opening and output
allocation. Three serial loops are timed independently. Total is their sum for
each repetition, reported as mean and sample SD. Rep 0 is warm-up. Sizes rotate
over ten measured runs. Fresh random keys and 256-byte plaintexts are prepared
outside timing; recovered plaintexts are checked after timing. No transaction
signature checks, ordering, scheduling, fees, logging or network time enter
Table 1. This measures selected operations, not total incremental overhead.

previous/ holds the old Table 1, full-phase timings and PDF. costs.csv is
legacy data and does not feed the new report. TestPaperEvaluation regenerates
the original experiments including the inputs for Tables 2–4.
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
