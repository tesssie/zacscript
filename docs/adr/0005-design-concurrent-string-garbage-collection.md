# Design concurrent string garbage collection

**Status** Implemented as an internal opt-in candidate; synchronous collection remains the default

Keep the existing collector as the default. The concurrent candidate implements the protocol below, but initial evaluation does not establish the required pause improvement and shows memory and throughput regressions. This ADR records the design and frozen evaluation contract; it does not recommend enabling the candidate by default.

## Context

[ADR 0004](0004-add-mark-and-sweep-garbage-collection.md) introduced a synchronous mark-and-sweep collector. `gc.go` scans roots, removes unreachable interned strings, and may rebuild the intern table before returning to the VM. The VM cannot execute instructions during that work. A baseline was recorded before implementing the concurrent candidate; evaluation limitations are recorded below.

The present runtime has one executing interpreter per VM and only immutable strings as managed heap objects. String values use canonical object identity for equality. The compiler allocates literals through the same interner as execution, and callers can supply chunks containing independently allocated strings. These properties are part of the correctness contract.

Go's runtime performs most marking and sweeping concurrently with application execution, with global coordination pauses and individual goroutine stack-scanning stops. Its initial global pause enables write barriers; it does not copy every application's roots in that pause. A background goroutine alone does not reproduce that design.

### Go also has collection pauses and overhead

Go reduces collection-related latency; it does not eliminate pauses or guarantee faster program completion. Background marking competes with application goroutines for CPU, pointer-write barriers add bookkeeping, and allocation assists require allocating goroutines to help when collection needs more progress. Global phase transitions and individual stack scans can also delay application work. Go coordinates this work through its allocator, scheduler, compiler barriers and GC pacer; adding a worker to Zacscript does not reproduce that integration. See the [Go GC guide's latency discussion](https://go.dev/doc/gc-guide#Latency).

Zacscript has two layers of memory management. Its collector removes references to logically dead language strings from the strong intern table. Go's collector subsequently reclaims the underlying Go objects when no Go references keep them reachable. Go cannot reclaim a string merely because the Zacscript program stopped using it while the intern table still retains it. Removing an entry does not guarantee immediate physical reclamation or an immediate RSS decrease.

For a programmer, synchronous collection means the affected VM temporarily stops making progress and then resumes automatically; it is not a deadlock or a request for manual cleanup. Allocation can trigger collection while compiling string literals or while executing operations such as concatenation. Concurrent collection overlaps some cleanup with execution, but root snapshots, interner locks, allocation-debt waits and final compaction can still delay that VM.

The goal is a measured reduction in collector-attributable delays at acceptable CPU, throughput and memory cost. It is not zero pauses, identical behavior to Go, or a general speedup from background execution alone.

## Decision

Implement an internal, opt-in concurrent candidate for the current string-only heap. Keep synchronous collection as the default and the correctness and performance baseline. Introduce no syntax, CLI output, concurrent-use guarantee for a VM, or public GC tuning API.

The candidate uses a snapshot-at-the-beginning approach for roots, one finite-lived background worker per collection cycle, and synchronized publication of interned strings. This is deliberately simpler than Go's hybrid write-barrier collector. Mutable reference-bearing objects would require a new tracing and barrier design before they could use this collector.

### Give the VM and worker separate responsibilities

Only the VM execution thread reads or modifies the live stack, global bindings, compiler state, and chunk contents. At a collection safe point, that thread copies string-bearing root values into a private snapshot. The worker reads that snapshot, never the VM's mutable slices or maps.

The snapshot includes live stack values, defined global values, constants in the executing chunk, and constants in the compiling chunk. Include any temporary values crossing a collection point. Caller-owned constants are resolved to this VM's canonical strings during marking; collection must not modify foreign objects or chunks.

Root-snapshot time is a real VM pause and grows with the root set. This proposal does not promise Go's stack-scanning strategy, constant-time pauses, or real-time execution.

### Use a defined collection cycle

1. **Start at a safe point.** The VM completes any in-progress publication, prepares the root snapshot, and starts a new cycle under the interner lock. Cycle identity, allocation protection, and the snapshot must be installed before the VM resumes. Only one cycle may be active per VM.
2. **Mark in the background.** The worker marks canonical strings reachable from the snapshot in bounded batches. There are no string-to-string edges to trace. Strings that become unreachable after the snapshot may survive this cycle; this is expected floating garbage.
3. **Finish marking.** The worker finishes the snapshot and any required publication bookkeeping before entering sweep under the interner lock. It does not concurrently read live roots to guess whether marking has finished. With immutable leaves and synchronous publication marking, no second full root snapshot is needed for this candidate. Future buffered barriers or graph tracing would require a new termination protocol.
4. **Sweep in the background.** Examine pre-cycle allocation candidates in bounded batches. Under the same lock used for lookup and insertion, remove only candidates not protected for the current cycle. Preserve canonical equality even when a lookup races with removal.
5. **Finish the cycle.** Merge survivors with protected new allocations, update accounting and the next trigger, release the snapshot and work storage, signal completion, and let the worker exit. Deferred shrink work must also be accounted for; it must not become an unmeasured large pause on the next lookup.

Safe points are required in execution and compilation, not just the bytecode loop. There must be no wait for a VM safe point while holding the interner lock. An idle VM must not leave a worker waiting indefinitely for an acknowledgment. Error paths and successive submissions must preserve the same phase and publication rules.

### Protect publication, including weak-table lookup

During an active cycle, every successful intern lookup marks the returned canonical object as protected for that cycle before releasing the interner lock. New objects are protected before insertion and publication. Both rules remain enabled through sweeping, not merely through marking.

If lookup wins the lock first, sweep must retain its returned object. If sweep removes an unreachable candidate first, a later lookup may create a new canonical object, but no live Zacscript reference may still require the removed identity. The root snapshot and protected publication rules establish that invariant. Keep text and hash immutable; removing an intern entry never manually frees or clears the underlying Go object.

For today's immutable strings, moving a value between stack slots and globals does not itself introduce a new object graph edge: the value was either reachable at the snapshot or entered through protected publication. Ordinary root-to-root moves therefore do not require Go's full hybrid pointer-write barrier. Audit all entry paths, including literals compiled after the snapshot, external chunks, runtime concatenation, and newly introduced native APIs. Any path that bypasses publication invalidates this argument.

### Make sweep candidates stable across table mutation

The worker must not retain a cursor into the current open-addressed bucket array while the VM can resize or rehash it. Use separate allocation inventories for pre-cycle candidates and allocations made during the cycle. Candidate traversal must remain valid when intern buckets move.

The candidate uses separate `stringNode` allocation links: detach the candidate list at cycle start, put new allocations on a separate list, and build a survivor list as candidates are processed. Join survivor and new-allocation lists at completion using retained tails rather than walking them under the lock. Never have the VM and worker mutate a candidate link concurrently. External nodes preserve the default collector's `ObjString` layout, unlike the originally considered intrusive links. They cost 16 bytes per string on the tested amd64 machine, plus a Go allocation. This extends ADR 0004's table-only inventory and its memory cost is included in the comparison.

Guard the intern table, protection metadata, candidate transitions, phase, and shared counters with a documented lock protocol. Delete by canonical object identity as well as text so a stale candidate cannot remove a replacement entry. Use a cycle identifier or equivalent metadata with defined initialization and rollover behavior. Neither a racy mark boolean nor changing an ordinary boolean to an atomic by itself makes the collector correct.

Bound each locked sweep batch. Table growth and compaction can still hold the lock for a long time; measure those stalls. If they dominate, incremental resizing or a different table layout needs its own design and measurements before claiming a low-pause result. Do not add sharding, bitmap indexing, or a generic object hierarchy without evidence that it is needed.

### Bound worker lifetime and collection debt

Start workers only for active cycles and ensure they terminate on completion. The current VM has no reset or cancellation API; the candidate adds none. Tests and diagnostics can join a finite cycle with `waitForGC()`. A future reset or cancellation API must join the worker before resetting or reclaiming shared metadata. Returning from an interpretation must not permit a worker to access caller-owned mutable data; only owned snapshots and managed interner state may remain in use.

New allocations during a slow cycle can accumulate garbage protected until the next cycle. Track this allocation debt and provide backpressure when the worker falls behind. The frozen experimental budget is `max(256 KiB, nextGC / 4)`, including inventory-node bytes. Before exceeding it, the allocating caller joins the active cycle without holding its lock; one oversized allocation is allowed after joining. This bounds new allocation debt, not total process memory or growth in reachable data. Include wait time in VM-stall measurements. Do not allow unbounded allocation debt or start overlapping cycles.

Preserve the existing managed-string trigger policy for the initial comparison: a 1 MiB floor and a target based on twice estimated live string bytes. Count concurrent allocations separately so sweep cannot overwrite their accounting. Memory estimates must include additional object metadata, allocation inventories, root snapshots, and worker buffers, with table capacity reported separately. Go remains responsible for physical storage reclamation.

### Do not conflate concurrency with mark-bit optimization

Alternating mark polarity avoids resetting every survivor's mark, but does not make collection concurrent. Go's inspected sweep code instead promotes a mark bitmap to allocation metadata and obtains cleared mark storage; some paths also clear inline marks. This proposal does not require copying Go's bitmap layout. Select marking metadata to satisfy synchronization and correctness first, then measure its cost.

## Measure against the unchanged synchronous collector

First instrument and record a reproducible baseline at [the synchronous collector revision](https://github.com/tesssie/zacscript/commit/b58262797570356bda080a0510b76aadb6147458). Use equivalent instrumentation on the candidate. Do not report existing retention tests as pause measurements: they establish reclamation and correctness, not concurrent performance.

Use the same Go toolchain, compiler flags, collection thresholds, input programs, hardware allocation, and Go host-GC settings. Record `GOMAXPROCS`, CPU quota, `GOGC`, `GOMEMLIMIT`, and available memory. Measure both one-CPU and multi-CPU configurations. Interleave repeated baseline and candidate runs with warm-up, rather than comparing unrelated single runs on a shared orb.

| Measurement | Required interpretation |
|---|---|
| VM stall p50, p95, p99, maximum, and total | Include snapshot work, explicit collector pauses, lock waits, allocation assistance, debt throttling, and return/cancellation waits. Attribute overlapping intervals without double-counting. |
| Instruction-progress gaps | Measure a controlled VM progress probe so scheduling delays or uninstrumented lock stalls cannot be hidden by a smaller named pause. Report host-Go-GC and OS scheduling effects where observable. |
| Wall-clock time and process CPU time | Report throughput loss and background CPU cost as well as pauses. Shorter pauses do not imply faster completion. |
| Managed memory high-water mark | Include payload, object metadata, snapshots, inventories, and work buffers. Report intern-table live entries, tombstones, and capacity separately. |
| Go heap and process RSS | Sample separately from managed estimates. Their timing depends on Go and the operating system; an intern-entry removal is not proof of an immediate RSS reduction. |
| Collection progress | Count completed cycles, reclaimed objects and bytes, floating garbage, outstanding debt, and worker completion. A stalled worker must not look like a low-pause collector. |

Use concatenation churn, a large live global set with temporary allocations, a root-heavy single compilation/execution, repeated intern hits and misses that trigger growth, and repeated REPL submissions including errors and recovery. Run small heaps too, where worker and synchronization overhead may dominate. Ensure memory and pause results reflect completed cycles, and report end-of-program drain time separately and in total runtime.

Collect enough cycle and stall events to support tail percentiles; record sample counts and run-to-run variability. Target at least 10,000 comparable collector-stall events for p99 analysis. If a workload cannot provide that within the bounded run budget, label its tail result inconclusive rather than claiming a speedup. Record tracing overhead with an instrumentation-disabled control.

### Freeze acceptance limits before implementation

Record the baseline and freeze workload sizes, run budget, allocation-debt budget, and numerical acceptance limits before implementing the concurrent candidate. Proposed initial gates are:

- No incorrect output, string-identity regression, data race, deadlock, or abandoned worker in the correctness and scheduling tests.
- At least a 50% reduction in p99 collector-attributable VM stalls on the preselected collector-bound workloads, with a reproducible absolute improvement larger than instrumentation and scheduling noise.
- No more than a 10% wall-time regression or a 20% process-CPU-time increase on any preselected workload, including small heaps. Evaluate single-CPU results separately rather than hiding them in an aggregate.
- No more than a 25% increase in peak accounted managed memory, including collector metadata, snapshots, inventories, and table storage. Report Go heap and RSS independently, and reject unexplained sustained growth or unbounded debt.

These percentages were frozen as engineering budgets before implementation, not inferred from candidate results. The minimum meaningful absolute p99 pause improvement was frozen at 10 microseconds, with five repetitions per configuration and a 90-second measurement-process budget. Change gates only by explicitly revising this ADR with a reason, not by moving them after seeing candidate results. If baseline pauses are negligible, results are noisy, or the candidate fails a gate, keep synchronous collection as the default.

## Verification before any default change

Retain all synchronous-collector behavior tests. Add deterministic scheduling hooks around snapshot publication, root marking, interner lookup/return, candidate deletion, insertion, resize, and cycle completion. Exercise both orders of lookup versus deletion, objects published during each phase, foreign constants, dropping the last root, compilation failure, runtime error, rescue, retry, `next`, and rapid VM reuse.

Compare generated program results with the synchronous implementation and an independent string-value model. Force cycles at allocation boundaries and force worker lag to exercise debt handling. Check that floating garbage is reclaimed after a later completed cycle once its last root is gone. Verify worker completion after execution stops, accounting reconciliation, and repeated alternating mark polarity. If cancellation is introduced later, verify it leaves no blocked goroutines.

Run `go test ./...`, repeated race-detector runs, `go vet ./...`, applicable upstream Lox tests, and bounded scheduling/property fuzz checks. A clean race-detector run alone does not prove publication or marking correctness. Separately publish benchmark commands, environment, raw samples, and a before/after summary before recommending a default change.

## Initial evaluation keeps the default unchanged

Evaluation used Go 1.27.4 on Linux amd64 in an orb reporting two CPUs and 3,931 MiB RAM. CPU-quota and memory-limit cgroup files were not exposed, so those limits were not independently verified. `GOGC=100`, `GOMEMLIMIT=off`, and `GOMAXPROCS=1` or `2` were fixed. The baseline was recorded before implementation; the comparison below uses five interleaved baseline/candidate repetitions per configuration, alternating which collector ran first. Each repetition included warm-up and instrumentation-enabled and instrumentation-disabled runs. Collector thresholds and workloads were unchanged.

Workloads were 6,000 concatenations across eight submissions; 1,200 live globals with 255-byte literals plus 2,500 concatenations across eight submissions; and 40 concatenations across 300 small submissions. Wall and CPU comparisons use instrumentation-disabled runs and include the final worker join. Memory is sampled accounting, including strings, nodes, snapshots, controller metadata and table capacity, not an exact peak. Temporary resize buffers, goroutine stacks and Go allocator overhead are not fully accounted for.

Medians of five runs, synchronous to concurrent:

| CPUs | Workload | Wall time (ms) | CPU time (ms) | Sampled accounted bytes |
|---|---|---:|---:|---:|
| 1 | Churn | 404.909 → 427.012 | 406.456 → 428.185 | 1,162,917 → 1,560,226 |
| 1 | Live roots | 101.052 → 104.491 | 101.466 → 104.180 | 1,277,938 → 1,958,219 |
| 1 | Small | 2.872 → 3.168 | 2.873 → 3.173 | 5,388 → 6,140 |
| 2 | Churn | 404.440 → 430.423 | 423.924 → 477.214 | 1,162,917 → 1,314,239 |
| 2 | Live roots | 96.971 → 111.181 | 106.792 → 138.699 | 1,277,938 → 1,947,960 |
| 2 | Small | 2.941 → 3.876 | 2.956 → 3.100 | 5,388 → 6,140 |

The two-CPU live-root workload regressed 14.7% in wall time and 29.9% in CPU time; sampled accounting increased 52.4%. The single-CPU live-root memory estimate increased 53.2%. These samples exceed the frozen promotion budgets. Short small-heap runs are noisy: their wall-time ranges overlap, and instrumentation added 36–80% overhead, so their exact percentage regressions should not be generalized.

Full interning-operation probes include collection start, lookup/insert, lock waits and allocation-debt waits; a separate VM probe records gaps between blocks of 64 instructions. Their intervals overlap and must not be summed. Median per-run p99 progress gaps did not improve in these samples: for example, two-CPU live roots changed from 119.335 to 133.536 microseconds. This is an instruction-progress observation, not an isolated collector-pause estimate.

Each CPU configuration recorded only 695 synchronous churn collections, 180 live-root collections and zero small-workload collections across the instrumented repetitions, below the 10,000 relevant-event target. Candidate cycle-start probes time root snapshot/start only, whereas baseline collection probes time the entire synchronous cycle; comparing those named intervals as equivalent pauses would be misleading. Tail improvement is therefore inconclusive, not a demonstrated success. Host-Go-GC and OS scheduling delays were not independently attributed. Go heap readings are endpoints, and RSS is process high-water, not per-workload reclaimed memory.

This is a bounded screening evaluation, not a complete promotion-grade benchmark. Detailed phase attribution, exact high-water accounting, larger tail-event samples and separately measured compilation-heavy/error-heavy workloads remain necessary before a default change. No gates were relaxed after seeing the candidate. Given the measured regressions and absent pause benefit, further performance work is a separate decision; the implementation remains internal and disabled in the CLI.

Commands, instrumented source copies, per-event nanosecond samples, all 120 per-run summaries and conformance records are attached to the [ADR artifact](https://ampcode.com/artifacts/concurrent-collector-adr-f0d10381-732e-4946-b380-edd53fa11fe2). Reproduce retained correctness checks with `go test ./... -count=1`, `go test -race ./... -count=1`, `go test -race -run '^(TestConcurrentGC|TestVMGC)' -count=20`, and `go vet ./...`. In either evaluation source directory, run `GOMAXPROCS=2 GOGC=100 GOMEMLIMIT=off go test -run '^TestEvaluateCollector$' -v -count=1`; set `GOMAXPROCS=1` for the single-CPU configuration. The optional `EVAL_RAW_DIR` must name an existing directory to retain raw events.

### Interpret the later CLI progress measurements separately

A later CLI experiment at [cca0850](https://github.com/tesssie/zacscript/commit/cca0850d6c3f085571d684a8d63d763e1dcdc9ca), documented with replayable evidence in the ADR artifact, measured intervals between successive print-operation timestamps during execution, after setup. It did not measure compilation time or isolate time spent inside Zacscript's collector. Each interval includes useful program work, preceding output, Zacscript collection or synchronization, Go GC effects and OS scheduling.

In the two-CPU live-root workload, the largest observed interval across five runs per mode was 26.271 ms synchronously versus 4.844 ms concurrently. Those maxima are observations, not guarantees or attributed GC-pause durations. The median per-run p99 interval worsened from 0.560 to 0.623 ms, while separate runs without per-print timestamps took 12.4% longer and used 25.7% more CPU. These are a different experiment from the initial evaluation above and do not replace its results or establish that Go avoids the observed delays.

Before promotion, correlate VM progress with Zacscript collection phases and waits, Go execution traces, and available scheduling evidence. Report unresolved attribution explicitly, avoid double-counting overlapping intervals, and validate peak-memory measurements independently. The later experiment rejected its process high-water RSS comparison because parent memory contaminated it across exec; endpoint Go-heap readings are not peak memory either. Improve copying or synchronization only where profiles support it, then repeat the frozen acceptance evaluation. A smaller single maximum is insufficient to enable the candidate, and the existing gates remain unchanged.

## Alternatives and consequences

- **Keep synchronous collection.** This is the default and the fallback. It remains the simplest option if measured pauses do not justify additional metadata and synchronization.
- **Incremental collection on the VM thread.** This avoids goroutine races but still requires publication rules between steps. It is a separate candidate if background scheduling and locks erase the benefit of concurrency.
- **Only alternate the mark bit.** This saves writes but does not overlap collection with execution or remove root-scan and table-rebuild pauses.
- **Copy Go's collector exactly.** Go integrates barriers, stack scanning, allocator spans, scheduler assists, and termination detection across its compiler and runtime. A literal port is disproportionate to a string-only VM and is not this decision.
- **Only rely on Go's GC.** Strong intern-table references still retain logically dead strings. Changing the interner to host weak references would be a different architecture requiring its own identity and lifetime analysis.

The candidate adds lock contention, worker scheduling, root snapshots, per-object tracking, and floating garbage. It may reduce tail stalls while increasing total execution time and memory. It does not make Zacscript pause-free or make simultaneous calls on one VM safe. Functions, closures, mutable containers, moving collection, exact Go barrier semantics, and bitmap-layout optimization are out of scope.

## Sources and implementation status

- Baseline: the linked synchronous collector revision. Candidate: `concurrent_gc.go`, with internal dispatch and shared root enumeration in `gc.go` and `vm.go`. Opt in before first allocation using `VM{concurrent: &concurrentCollector{}}`; a zero-value VM and the CLI remain synchronous.
- The worker marks and sweeps in batches of 64 under the interner mutex and yields between batches. It uses alternating mark polarity, stable external allocation inventories, and publication marking through sweep. Final table compaction is still a whole-table locked operation and is not claimed to have bounded latency.
- `gc_test.go` exercises both collectors. `concurrent_gc_test.go` freezes the worker at phase boundaries to check both lookup/deletion orders, VM progress, protected new objects, growth during sweep, later reclamation of floating garbage, accounting, debt waits, oversized allocation, automatic collection, and idle completion.
- Verification passed: full tests, full race tests, vet, 20 repeated race-detector runs of GC tests, and 91 applicable upstream Lox cases for each mode. A bounded 20-second concurrent/independent-model fuzz run completed 75,333 executions. An additional race-enabled, 10-second fuzz run executed 3,625 cases against both collectors and the same independent model. Fuzz inputs longer than 96 bytes were skipped; operations included concatenation, assignment, equality, rescued errors and `next`, with cycles forced between submissions and worker yields at phase boundaries. These checks are evidence, not proof of absence of races or semantic bugs.
- The evaluation above records measurements and limitations. The frozen promotion gates have not been met; keep the default unchanged.
- [Go garbage collector guide](https://go.dev/doc/gc-guide), especially GC cycles and latency.
- Go 1.27.4 source inspected in this orb: `runtime/mgc.go` for phase coordination and root scanning, `runtime/mgcsweep.go` for concurrent sweeping and bitmap handoff, and `runtime/mheap.go` for mark-bitmap arena reuse. These inform the comparison; they do not imply Zacscript implements Go's protocol.
- [Crafting Interpreters, Chapter 26](https://craftinginterpreters.com/garbage-collection.html), the basis of the synchronous collector.
