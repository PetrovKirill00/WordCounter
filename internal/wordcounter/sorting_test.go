package wordcounter

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"testing"
)

const inputFilename = "testdata/allWords.txt"

var getAllWords = sync.OnceValue(func() []WordCount {
	fmt.Fprintln(os.Stderr, "Parsing input text file")
	inputFile, err := os.Open(inputFilename)
	if err != nil {
		panic(err)
	}
	defer inputFile.Close()
	mp, err := CountWords(inputFile)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(os.Stderr, "Finished parsing")
	return MapToWordCount(mp)
})

func generateWordCounts(nTests, size int) [][]WordCount {
	res := make([][]WordCount, 0, nTests)
	allWords := getAllWords()
	for range nTests {
		counts := make(map[string]int64, size)

		for range size {
			counts[allWords[rand.IntN(len(allWords))].Word] += 1
		}

		sample := make([]WordCount, 0, len(counts))
		for word, cnt := range counts {
			sample = append(sample, WordCount{word, cnt})
		}

		res = append(res, sample)
	}
	return res
}

var getTests = sync.OnceValue(func() [][]WordCount {
	const nTests = 10
	const size = 5_000
	return generateWordCounts(nTests, size)
})

var getBenchmarks = sync.OnceValue(func() [][]WordCount {
	const nBenchmarks = 200
	const size = 500_000
	fmt.Fprintln(os.Stderr, "Generating benchmarks")
	benchmarks := generateWordCounts(nBenchmarks, size)
	fmt.Fprintln(os.Stderr, "Finished generating benchmarks")
	return benchmarks
})

func testSingle(t *testing.T, sample []WordCount, sortFunc func([]WordCount) []WordCount) {
	t.Helper()

	data1 := slices.Clone(sample)
	correct := StandardSortWordCounts(data1)

	data2 := slices.Clone(sample)
	mine := sortFunc(data2)

	if !slices.Equal(mine, correct) {
		t.Error("incorrect result")
	}
}

func testSort(t *testing.T, sortFunc func([]WordCount) []WordCount) {
	tests := getTests()
	for _, sample := range tests {
		testSingle(t, sample, sortFunc)
	}
	allWords := getAllWords()
	testSingle(t, allWords, sortFunc)
}

func TestSequentialMergeSort(t *testing.T) {
	testSort(t, SequentialMergeSort)
}

func TestParallelMergeSort(t *testing.T) {
	testSort(t, ParallelMergeSort)
}

func TestTrieSort(t *testing.T) {
	testSort(t, TrieSort)
}

var benchmarkSink []WordCount

func BenchmarkStandardSort(b *testing.B) {
	benchmarks := getBenchmarks()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		for _, sample := range benchmarks {
			b.StopTimer()
			data := slices.Clone(sample)
			b.StartTimer()

			benchmarkSink = StandardSortWordCounts(data)
		}
	}

	b.ReportMetric(
		float64(b.Elapsed().Nanoseconds())/float64(b.N*len(benchmarks)),
		"ns/sample",
	)
	b.ReportMetric(0, "ns/op")
}

func BenchmarkMergeSort(b *testing.B) {
	benchmarks := getBenchmarks()

	insertionSizesChokePoints := []int{
		5, 9, 10, 18, 19, 37, 38, 74, 75,
	}

	for _, insertionSize := range insertionSizesChokePoints {
		b.Run(fmt.Sprintf("insertionSize_%d", insertionSize), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, sample := range benchmarks {
					b.StopTimer()
					data := slices.Clone(sample)
					b.StartTimer()

					benchmarkSink = mergeSortInsertionSize(data, insertionSize)
				}
			}
			b.StopTimer()
			b.ReportMetric(
				float64(b.Elapsed().Nanoseconds())/float64(b.N*len(benchmarks)),
				"ns/sample",
			)
			b.ReportMetric(0, "ns/op")
		})
	}
}

func BenchmarkParallelMergeSort(b *testing.B) {
	benchmarks := getBenchmarks()

	insertionSizesChokePoints := []int{
		5, 9, 10, 18, 19, 37, 38, 74, 75,
	}

	parallelSizesChokePoints := []int{
		26_000, 27_000, 28_000, 29_000,
		30_000, 31_000, 32_000,
	}

	for _, insertionSize := range insertionSizesChokePoints {
		for _, parallelSize := range parallelSizesChokePoints {
			b.Run(fmt.Sprintf("insertionSize_%d parallelSize_%d", insertionSize, parallelSize), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, sample := range benchmarks {
						b.StopTimer()
						data := slices.Clone(sample)
						b.StartTimer()

						benchmarkSink = parallelMergeSortParallelSize(data, insertionSize, parallelSize)
					}
				}
				b.StopTimer()
				b.ReportMetric(
					float64(b.Elapsed().Nanoseconds())/float64(b.N*len(benchmarks)),
					"ns/sample",
				)
				b.ReportMetric(0, "ns/op")
			})
		}
	}
}

func BenchmarkTrieSort(b *testing.B) {
	benchmarks := getBenchmarks()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		for _, sample := range benchmarks {
			b.StopTimer()
			data := slices.Clone(sample)
			b.StartTimer()

			benchmarkSink = TrieSort(data)
		}
	}

	b.ReportMetric(
		float64(b.Elapsed().Nanoseconds())/float64(b.N*len(benchmarks)),
		"ns/sample",
	)
	b.ReportMetric(0, "ns/op")
}
