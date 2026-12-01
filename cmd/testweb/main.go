package main

import (
	"fmt"
	"log"
	"net/http"
)

func main() {
	http.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		fmt.Fprint(w, `
            <html>
                <body>
                    <p>apple apple banana</p>
                    <a href="/b">B</a>
                </body>
            </html>
        `)
	})

	http.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		fmt.Fprint(w, `
            <html>
                <body>
                    <p>banana cherry</p>
                    <a href="/c">C</a>
                </body>
            </html>
        `)
	})

	http.HandleFunc("/c", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		fmt.Fprint(w, `
            <html>
                <body>
                    <p>apple cherry cherry</p>
                    <a href="/a">A</a>
                </body>
            </html>
        `)
	})

	http.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		fmt.Fprint(w, `
			{
				"query": {
					"pages": [
						{
							"fullurl": "http://127.0.0.1:8080/a"
						}
					]
				}
			}
		`)
	})

	log.Println("test HTTP server listening on 127.0.0.1:8080")

	if err := http.ListenAndServe("127.0.0.1:8080", nil); err != nil {
		log.Fatal(err)
	}
}
