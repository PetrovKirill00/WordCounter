package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"testing"
)

const inputFilename = "allWords.txt"

var getAllWords = sync.OnceValue(func() []wordCount {
	fmt.Fprintln(os.Stderr, "Parsing input text file")
	inputFile, err := os.Open(inputFilename)
	if err != nil {
		panic(err)
	}
	defer inputFile.Close()
	mp, err := countWords(inputFile)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(os.Stderr, "Finished parsing")
	return mapToWordCount(mp)
})

func generateWordCounts(nTests, size int) [][]wordCount {
	res := make([][]wordCount, 0, nTests)
	allWords := getAllWords()
	for range nTests {
		counts := make(map[string]int64, size)

		for range size {
			counts[allWords[rand.IntN(len(allWords))].word] += 1
		}

		sample := make([]wordCount, 0, len(counts))
		for word, cnt := range counts {
			sample = append(sample, wordCount{word, cnt})
		}

		res = append(res, sample)
	}
	return res
}

var getTests = sync.OnceValue(func() [][]wordCount {
	const nTests = 10
	const size = 5_000
	return generateWordCounts(nTests, size)
})

var getBenchmarks = sync.OnceValue(func() [][]wordCount {
	const nBenchmarks = 200
	const size = 500_000
	fmt.Fprintln(os.Stderr, "Generating benchmarks")
	benchmarks := generateWordCounts(nBenchmarks, size)
	fmt.Fprintln(os.Stderr, "Finished generating benchmarks")
	return benchmarks
})

func testSingle(t *testing.T, sample []wordCount, sortFunc func([]wordCount) []wordCount) {
	t.Helper()

	data1 := slices.Clone(sample)
	correct := standardSortWordCounts(data1)

	data2 := slices.Clone(sample)
	mine := sortFunc(data2)

	if !slices.Equal(mine, correct) {
		t.Error("incorrect result")
	}
}

func testSort(t *testing.T, sortFunc func([]wordCount) []wordCount) {
	tests := getTests()
	for _, sample := range tests {
		testSingle(t, sample, sortFunc)
	}
	allWords := getAllWords()
	testSingle(t, allWords, sortFunc)
}

func TestSequentialMergeSort(t *testing.T) {
	testSort(t, sequentialMergeSort)
}

func TestParallelMergeSort(t *testing.T) {
	testSort(t, parallelMergeSort)
}

func TestTrieSort(t *testing.T) {
	testSort(t, trieSort)
}

var benchmarkSink []wordCount

func BenchmarkStandardSort(b *testing.B) {
	benchmarks := getBenchmarks()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		for _, sample := range benchmarks {
			b.StopTimer()
			data := slices.Clone(sample)
			b.StartTimer()

			benchmarkSink = standardSortWordCounts(data)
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

			benchmarkSink = trieSort(data)
		}
	}

	b.ReportMetric(
		float64(b.Elapsed().Nanoseconds())/float64(b.N*len(benchmarks)),
		"ns/sample",
	)
	b.ReportMetric(0, "ns/op")
}
