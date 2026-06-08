package main

import (
	"flag"
	"fmt"
	"os"
)

func countFile() {
	inputFileName := flag.String("input", "input.txt", "input file")
	outputFileName := flag.String("output", "output.txt", "output file")
	flag.Parse()

	inputFile, err := os.Open(*inputFileName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	wordsCounted, err := countWords(inputFile)
	closeErr := inputFile.Close()

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if closeErr != nil {
		fmt.Fprintln(os.Stderr, closeErr)
		os.Exit(1)
	}

	wordsListed := mapToWordCount(wordsCounted)
	wordsSorted := sequentialMergeSort(wordsListed)

	outputFile, err := os.Create(*outputFileName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	err = writeWordCounts(wordsSorted, outputFile)
	closeErr = outputFile.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if closeErr != nil {
		fmt.Fprintln(os.Stderr, closeErr)
		os.Exit(1)
	}
}

func main() {
	bootServer()
}
