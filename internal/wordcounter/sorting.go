package wordcounter

import (
	"cmp"
	"runtime"
	"slices"
	"sync"
)

func StandardSortWordCounts(counts []WordCount) []WordCount {
	slices.SortFunc(counts, func(a, b WordCount) int {
		return cmp.Compare(a.Word, b.Word)
	})
	return counts
}

// insertionSort sorts inplace slice of indices
func insertionSort(inds []int, counts []WordCount) {
	for i := 1; i < len(inds); i++ {
		x := inds[i]
		j := i - 1

		for j >= 0 && counts[inds[j]].Word > counts[x].Word {
			inds[j+1] = inds[j]
			j--
		}
		inds[j+1] = x
	}
}

const bestSequentialMergeSortInsertionSize = 19

func SequentialMergeSort(counts []WordCount) []WordCount {
	return mergeSortInsertionSize(counts, bestSequentialMergeSortInsertionSize)
}

// merge merges two sorted slices into one
func merge(left, right []int, counts []WordCount) []int {
	res := make([]int, 0, len(right)+len(left))
	p1, p2 := 0, 0
	for p1 < len(left) && p2 < len(right) {
		if counts[left[p1]].Word <= counts[right[p2]].Word {
			res = append(res, left[p1])
			p1++
		} else {
			res = append(res, right[p2])
			p2++
		}
	}
	for p1 < len(left) {
		res = append(res, left[p1])
		p1++
	}
	for p2 < len(right) {
		res = append(res, right[p2])
		p2++
	}
	return res
}

func mergeSortInsertionSize(counts []WordCount, insertionSize int) []WordCount {
	n := len(counts)
	inds := make([]int, 0, n)
	for i := range counts {
		inds = append(inds, i)
	}
	var mergeSort func(int, int) []int
	mergeSort = func(l, r int) []int {
		if r-l <= insertionSize {
			res := slices.Clone(inds[l:r])
			insertionSort(res, counts)
			return res
		}
		mid := l + (r-l)/2
		left := mergeSort(l, mid)
		right := mergeSort(mid, r)
		return merge(left, right, counts)
	}
	inds = mergeSort(0, n)
	res := make([]WordCount, n)
	for i, ind := range inds {
		res[i] = counts[ind]
	}
	return res
}

const bestParallelMergeSortInsertionSize = 75
const bestParallelSize = 27_000

func ParallelMergeSort(counts []WordCount) []WordCount {
	return parallelMergeSortParallelSize(counts, bestParallelMergeSortInsertionSize, bestParallelSize)
}

func parallelMergeSortParallelSize(counts []WordCount, insertionSize, parallelSize int) []WordCount {
	workers := runtime.GOMAXPROCS(0) - 1
	if workers < 0 {
		workers = 0
	}
	n := len(counts)
	inds := make([]int, 0, n)
	for i := range counts {
		inds = append(inds, i)
	}
	sem := make(chan struct{}, workers)
	tryAcquire := func() bool {
		select {
		case sem <- struct{}{}:
			return true
		default:
			return false
		}
	}
	release := func() {
		<-sem
	}
	var mergeSort func(int, int) []int
	mergeSort = func(l, r int) []int {
		if r-l <= insertionSize {
			res := slices.Clone(inds[l:r])
			insertionSort(res, counts)
			return res
		}
		mid := l + (r-l)/2
		wg := sync.WaitGroup{}
		var left []int
		if r-l >= parallelSize && tryAcquire() {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer release()
				left = mergeSort(l, mid)
			}()
		} else {
			left = mergeSort(l, mid)
		}
		right := mergeSort(mid, r)
		wg.Wait()
		return merge(left, right, counts)
	}
	inds = mergeSort(0, n)
	res := make([]WordCount, n)
	for i, ind := range inds {
		res[i] = counts[ind]
	}
	return res
}

func TrieSort(counts []WordCount) []WordCount {
	uniqueSymbolsMap := make(map[byte]bool, 64)
	totalSymbols := 0
	longest := 0
	for _, wc := range counts {
		totalSymbols += len(wc.Word)
		longest = max(longest, len(wc.Word))
		for i := range len(wc.Word) {
			uniqueSymbolsMap[wc.Word[i]] = true
		}
	}
	uniqueSymbols := len(uniqueSymbolsMap)
	sortedSymbols := make([]byte, 0, uniqueSymbols)
	for symbol := range uniqueSymbolsMap {
		sortedSymbols = append(sortedSymbols, symbol)
	}
	slices.Sort(sortedSymbols)
	symbolToIndex := make([]int, 256)
	for i, symbol := range sortedSymbols {
		symbolToIndex[symbol] = i
	}
	type trieNode struct {
		count int64
		to    []int
	}
	trie := make([]trieNode, 0, totalSymbols+1)
	// root
	trie = append(trie, trieNode{
		0,
		make([]int, uniqueSymbols+1),
	})
	for _, wc := range counts {
		cur := 0
		for i := 0; i < len(wc.Word); i++ {
			index := symbolToIndex[wc.Word[i]]
			if trie[cur].to[index] == 0 {
				trie[cur].to[index] = len(trie)
				trie = append(trie, trieNode{
					0,
					make([]int, uniqueSymbols+1),
				})
			}
			cur = trie[cur].to[index]
		}
		trie[cur].count += wc.Count
	}
	counts = counts[:0]
	prefix := make([]byte, 0, longest)
	var rec func(int)
	rec = func(cur int) {
		if trie[cur].count > 0 {
			counts = append(counts, WordCount{
				string(prefix),
				trie[cur].count,
			})
		}
		for i := 0; i < len(sortedSymbols); i++ {
			index := symbolToIndex[sortedSymbols[i]]
			if trie[cur].to[index] != 0 {
				prefix = append(prefix, sortedSymbols[i])
				rec(trie[cur].to[index])
				prefix = prefix[:len(prefix)-1]
			}
		}
	}
	rec(0)
	return counts
}
