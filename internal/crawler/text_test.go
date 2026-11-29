package crawler

import (
	"reflect"
	"testing"
)

func TestCountWords(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]int64
	}{
		{
			name:  "empty text",
			input: "",
			want:  map[string]int64{},
		},
		{
			name:  "simple English",
			input: "Hello, world! Hello!",
			want: map[string]int64{
				"hello": 2,
				"world": 1,
			},
		},
		{
			name:  "Russian and case normalization",
			input: "Привет, мир! ПРИВЕТ!",
			want: map[string]int64{
				"привет": 2,
				"мир":    1,
			},
		},
		{
			name:  "hyphens and numbers",
			input: "Go-go 2026",
			want: map[string]int64{
				"go":   2,
				"2026": 1,
			},
		},
		{
			name:  "only punctuation",
			input: "...!?;---",
			want:  map[string]int64{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := countWords(tt.input)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExtractText(t *testing.T) {
	input := []byte(`
		<html>
			<head>
				<title>WordCount</title>
			</head>
			<body>
				<h1>Привет, мир!</h1>
				<p>Я изучаю Go.</p>
				<script>console.log("hello")</script>
			</body>
		</html>
	`)

	got, err := extractText(input)
	if err != nil {
		t.Fatal(err)
	}

	want := "Привет, мир! Я изучаю Go."
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
