# MEVless

Go 1.22+ single-process research prototype. No EVM, network or consensus client.
Block heights model time. One synthetic sender submits signed AES-256-GCM
ciphertexts with SHA-256 key commitments. Ed25519 authenticates both messages.
The miner sorts by decreasing prepaid fee (stable ties), locks reserve and
rejects repeated sender nonces. For ordering height i, finality F and window W,
reveals are eligible at i+F+1 through i+F+W inclusive. A signed wrong key
invalidates the entry. Missing keys expire after the last opportunity.
Only complete ready batches run in FIFO order. Log execution emits a payload
digest. Fees accumulate in one sink. There is no separate miner payout,
independent block validator, persistent storage or execution finality model.

## Planned commands (no measurements included)

    go run .
    go test ./...
    go test -run '^$' -bench . -benchmem -count 5
    go run . -csv -blocks 1100 -rate 500 -seed 1 > blocks.csv 2> transactions.csv

Use separate output paths for each run. Confirm successful exit before parsing
stderr as transaction CSV. Record commit, CPU, OS, Go version and flags.
Tests cover pipeline blocking and expiry, fee conservation, ordering,
early/duplicate/forged messages, last-block inclusion and signed wrong keys.
Benchmarks use 256-byte payloads and measure encryption plus signing, signature
verification and commitment check plus decryption separately.

## Synthetic inputs and study design

Baseline is the CSV command above. Change one factor at a time, seeds 1–5.
The seed repeats workload draws for a given configuration, not cryptographic
randomness. Key generation and GCM nonces use crypto/rand. Payload bytes are
synthetic. Prepaid fees are uniform integers 1–10. Reserve is payload length
plus 31 (28 bytes AEAD overhead, 1 verification unit, 2 authorized execution
units). Logging consumes 1 unit. These are modeling choices, not gas prices.

| Flag | Baseline | Planned values |
|---|---:|---|
| rate (tx/block) | 500 | 100, 500, 1000, 1200 |
| bytes | 256 | 128, 256, 1024, 4096 |
| finality | 1 | 0, 1, 2, 4 |
| window | 4 | 1, 2, 4, 8, 16 |
| delay (extra blocks) | 0 | 0, 1, 3, 4 |
| hold (fraction per transaction) | 0 | 0, .001, .01, .05 |
| bad (signed wrong key fraction) | 0 | 0, .001, .01 |
| omit (probability of skipping all reveals this block) | 0 | 0, .1, .3 |
| reveal-limit | 1000 | 250, 500, 1000, 2000 |
| capacity (orders/block) | 1000 | 250, 500, 1000 |
| gas (units/block) | 2000 | 500, 1000, 2000 |

Hold and bad are mutually exclusive. Omitted or excess messages retry FIFO
until deadline. Include a joint hold × window sweep to study blocking.
The simulator drains the queue after arrivals stop. High overload grows the
pool and sorting cost. Check queue growth before calling any result steady.

## Data and analysis

- blocks.csv records counts by height. revealed excludes invalid keys.
  step_ns measures wall time inside Chain.Step only, excluding client work,
  delivery scheduling and CSV output. Report p50/p95/p99 and total executed
  divided by summed step seconds as local processing throughput.
- For heights 101–1100, divide total executed by 1000 for tx/block.
  Divide again by a declared scenario interval (e.g. 2 s) for modeled TPS.
  Exclude drain blocks. Report backlog and flag processing overruns.
- transactions.csv has one row per ordered transaction after batch removal.
  Use the cohort submitted at heights 101–1100, including drain outcomes.
  For executed rows report p50/p95/p99 of executed minus submitted in blocks.
  Multiply by scenario interval for modeled seconds. Break down waiting using
  ordered, final, resolved, ready and executed heights. Submission occurs
  before ordering at the same height. Zero executed height means skipped.
- Report invalid and expired fractions separately, honest expiry rate,
  and per-batch early readiness (ready < final + window). Summarize each
  seed separately, then give median and range across seeds.
- These results cannot establish distributed TPS or network latency.

## Local multi-process experiments (planned, not yet run)

The original command and the optional simulate subcommand use one process.
Cluster mode defaults to four workers. For a matched scaling experiment:

    go build -o /tmp/mevless-local .
    for n in 4 8 12; do
      /tmp/mevless-local cluster -nodes "$n" -csv -blocks 1100 -rate 500 -seed 1 > "blocks-$n.csv" 2> "tx-$n.csv" || break
    done

Start with a short smoke run using default load. Repeat with seeds 1–5
and unique filenames. TestReplicaAgreement exercises replica logic in memory
including rejection of missing execution records. It does not launch processes.

The parent is a workload driver and separate reference replay. It sends new
transactions and eligible keys to all workers on ephemeral loopback HTTP ports.
Each child maintains its own pool and chain, staging the next transition from
identical inputs. Proposer (height - 1) modulo N broadcasts its full block.
Peers require exact equality with their independently computed block and a
rolling SHA-256 digest over prior digest, block, account, fees and active queue.
Any discrepancy or unavailable participant aborts the run. There is no fork
recovery, Byzantine consensus, WAN emulation or fixed wall-clock block time.
The experiment measures synchronous replication on one shared host.

Cluster CSV adds nodes, zero-based proposer, round_ns (input dispatch through
all acknowledgments), json_bytes (aggregate request and response bodies,
excluding headers), digest and cumulative wall_ns at acknowledgment. For
heights 101–1100 divide executed count by (wall_ns[1100]-wall_ns[100])/1e9
for whole-harness TPS including driver and reference replay between rounds.
step_ns is the parent's separate reference run. Report latency_ns percentiles
from dispatch to acknowledgment of execution for executed transactions only.
Compare JSON bytes per execution and round time across node counts. Compare
digests within a run only; encryption randomness changes them across runs.
