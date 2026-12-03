"""Measure Python dict with the key sets used by BenchmarkHashTables."""

from statistics import median
from time import perf_counter_ns


def measure(size, workload, operations):
    keys = [f"key-0-{i:08d}" for i in range(size)]
    other = [f"key-1-{i:08d}" for i in range(size)]
    table = {} if workload == "build" else dict.fromkeys(keys, 1)
    start = perf_counter_ns()
    if workload == "build":
        for _ in range(operations):
            table = {}
            for key in keys:
                table[key] = 1
    elif workload == "churn":
        for i in range(operations):
            index = i % size
            if i // size % 2:
                del table[other[index]]
                table[keys[index]] = 1
            else:
                del table[keys[index]]
                table[other[index]] = 1
    elif workload == "hit":
        for i in range(operations):
            table[keys[i % size]]
    elif workload == "miss":
        for i in range(operations):
            table.get(other[i % size])
    else:
        for i in range(operations):
            keys[i % size]
    return (perf_counter_ns() - start) / operations


if __name__ == "__main__":
    for size in (8, 8192):
        for workload in ("baseline", "hit", "miss", "build", "churn"):
            operations = max(1, 200_000 // size) if workload == "build" else 200_000
            samples = [measure(size, workload, operations) for _ in range(5)]
            print(f"Python/{workload}/{size} {median(samples):.2f} ns/op")
