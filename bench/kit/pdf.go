package kit

import (
	"bytes"
	"fmt"
	"math/rand/v2"
)

// PDF makes one with so many pages and about so many bytes. n makes it another one.
func PDF(n uint64, pages, size int) []byte {
	var b bytes.Buffer
	var at []int
	object := func(text string) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), text)
	}
	b.WriteString("%PDF-1.4\n")
	object("<< /Type /Catalog /Pages 2 0 R >>")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 4+i)
	}
	object(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, pages))
	fill := make([]byte, max(size, 16))
	r := rand.New(rand.NewPCG(n, 1))
	for i := range fill {
		fill[i] = "0123456789abcdef"[r.IntN(16)]
	}
	object(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(fill), fill))
	for range pages {
		object("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] >>")
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, a := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", a)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return b.Bytes()
}
