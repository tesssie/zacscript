# Measure CRuby Hash with the key sets used by BenchmarkHashTables.

def measure(size, workload, operations)
  keys = Array.new(size) { |i| format("key-0-%08d", i).freeze }
  other = Array.new(size) { |i| format("key-1-%08d", i).freeze }
  table = {}
  keys.each { |key| table[key] = 1 } unless workload == "build"
  start = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
  case workload
  when "build"
    operations.times do
      table = {}
      keys.each { |key| table[key] = 1 }
    end
  when "churn"
    operations.times do |i|
      index = i % size
      if (i / size).odd?
        table.delete(other[index])
        table[keys[index]] = 1
      else
        table.delete(keys[index])
        table[other[index]] = 1
      end
    end
  when "hit"
    operations.times { |i| table[keys[i % size]] }
  when "miss"
    operations.times { |i| table[other[i % size]] }
  else
    operations.times { |i| keys[i % size] }
  end
  (Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) - start).fdiv(operations)
end

[8, 8192].each do |size|
  %w[baseline hit miss build churn].each do |workload|
    operations = workload == "build" ? [1, 200_000 / size].max : 200_000
    samples = Array.new(5) { measure(size, workload, operations) }
    puts format("CRuby/%s/%d %.2f ns/op", workload, size, samples.sort[2])
  end
end
