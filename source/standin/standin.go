// Package standin is a source as somebody else may write it, for tests: one
// that answers well, or fails in a manner of its own. Nothing else uses it.
package standin

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

var hello = `{"afloat":1,"id":"standin","name":"Stand-in","sites":["` + cmp.Or(os.Getenv("AFLOAT_STANDIN_SITE"), "standin.example") + `"],"can":["search","open","after","ask","stream"]}`

// Run answers on this process's standard input and output, in the manner how.
func Run(how string) {
	if how == "silent" {
		time.Sleep(time.Minute)
	}
	if how == "leaves" { // its process group, for that of who started it
		leaves()
	}
	if how == "traced" { // by one of its own, so that whoever started it isn't told of its end
		traced()
	}
	if how == "mumbles" { // and never reads
		fmt.Println(hello)
		for {
			fmt.Println(`{"n":999999,"still":true}`)
			time.Sleep(20 * time.Millisecond)
		}
	}
	if how == "stuck" { // ends at the first question, and says nothing in its next run
		mark := os.Getenv("AFLOAT_STANDIN_MARK")
		if _, err := os.Stat(mark); err == nil {
			time.Sleep(time.Minute)
		}
		os.WriteFile(mark, nil, 0o600)
	}
	fmt.Println(hello)
	if how == "noisy" {
		go func() {
			for {
				fmt.Println(`{"n":0}`)
			}
		}()
	}
	long := 200 // seconds
	if n, err := strconv.Atoi(os.Getenv("AFLOAT_STANDIN_LONG")); err == nil {
		long = n
	}
	one := func(id string) string {
		return fmt.Sprintf(`{"id":"%[1]s","address":"https://standin.example/%[1]s","title":"Song %[1]s","artist":"Nobody","length":%[2]d,"public":true}`, id, long)
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var q struct {
			N                   int64
			Ask, Words, Address string
		}
		json.Unmarshal(in.Bytes(), &q)
		switch how {
		case "hangs", "leaves":
			continue
		case "crashes", "stuck":
			os.Exit(1)
		case "rubbish":
			fmt.Println("<html>")
			continue
		case "large":
			if q.Words == "large" {
				fmt.Printf(`{"n":%d,"songs":["%s"]}`+"\n", q.N, strings.Repeat("x", 5<<20))
				continue
			}
		case "pieces":
			switch q.Words {
			case "a hole":
				fmt.Printf(`{"n":%[1]d,"songs":[%[2]s],"more":true}`+"\n"+`{"n":%[1]d,"songs":["broken],"more":true}`+"\n"+`{"n":%[1]d,"songs":[%[2]s],"count":3}`+"\n", q.N, one("a"))
				continue
			case "no count":
				fmt.Printf(`{"n":%[1]d,"songs":[%[2]s],"more":true}`+"\n"+`{"n":%[1]d}`+"\n", q.N, one("a"))
				continue
			case "whole":
				fmt.Printf(`{"n":%[1]d,"songs":[%[2]s],"more":true}`+"\n"+`{"n":%[1]d,"songs":[%[2]s],"count":2}`+"\n", q.N, one("a"))
				continue
			case "ends":
				fmt.Printf(`{"n":%[1]d,"songs":[%[2]s],"more":true}`+"\n", q.N, one("a"))
				os.Exit(0)
			case "for ever":
				for {
					fmt.Printf(`{"n":%[1]d,"songs":[%[2]s],"more":true}`+"\n", q.N, one("a"))
				}
			case "other things": // that nobody asked for
				for range 3000 {
					fmt.Printf(`{"n":%[1]d,"so_far":{"name":"likes","likes":[{"id":"a"}]},"parts":[{"name":"x"}],"step":{"what":"x"},"private":["a"]}`+"\n", q.N)
				}
			}
		case "more":
			for name := strings.Repeat("x", 3<<20); ; {
				if _, err := fmt.Printf(`{"n":%d,"more":true,"songs":[{"id":"a","address":"https://standin.example/a","title":"%s"}]}`+"\n", q.N, name); err != nil {
					return
				}
			}
		case "crowded":
			fmt.Printf(`{"n":%d,"songs":[{}%s]}`+"\n", q.N, strings.Repeat(",{}", 1300000))
			continue
		case "endless":
			for {
				fmt.Print(strings.Repeat("x", 1<<16))
			}
		}
		if how == "busy" && q.Ask != "open" {
			fmt.Printf(`{"n":%d,"error":"limited","why":"HTTP error 429"}`+"\n", q.N)
			continue
		}
		switch q.Ask {
		case "search":
			fmt.Printf(`{"n":%d,"songs":[%s,{"id":"y","address":"https://www.youtube.com/watch?v=abcdefghij1","title":"Another's page"},{"id":"soundcloud:1","address":"https://standin.example/x","title":"Not mine"}]}`+"\n", q.N, one("a"))
		case "open":
			if id := path.Base(q.Address); id != "l" {
				fmt.Printf(`{"n":%d,"songs":[%s]}`+"\n", q.N, one(id))
				continue
			}
			fmt.Printf(`{"n":%d,"list":{"id":"l","title":"All"},"songs":[%s,%s]}`+"\n", q.N, one("a"), one("b"))
		case "after":
			fmt.Printf(`{"n":%d,"songs":[%s]}`+"\n", q.N, one("b"))
		case "ask":
			fmt.Printf(`{"n":%d,"error":"limited"}`+"\n", q.N)
		case "stream":
			u := cmp.Or(os.Getenv("AFLOAT_STANDIN_MEDIA"), "https://media.standin.example") + "/" + path.Base(q.Address)
			if strings.HasSuffix(q.Address, "bad") {
				u = "file:///etc/passwd"
			}
			fmt.Printf(`{"n":%d,"stream":{"url":%q,"length":%d}}`+"\n", q.N, u, long)
		}
	}
}
