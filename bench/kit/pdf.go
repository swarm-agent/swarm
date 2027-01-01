package kit

import (
	"bytes"
	"fmt"
	"math/rand/v2"
)

// PDF makes one with so many pages and about so many bytes. n makes it another one.
func PDF(n uint64, pages, size int) []byte {
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 4+i)
	}
	fill := make([]byte, max(size, 16))
	r := rand.New(rand.NewPCG(n, 1))
	for i := range fill {
		fill[i] = "0123456789abcdef"[r.IntN(16)]
	}
	objects := []string{fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, pages), stream(string(fill))}
	for range pages {
		objects = append(objects, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] >>")
	}
	return pdfOf(objects...)
}

// Paper is a PDF of one page with these words on it, in large letters. They have no brackets.
func Paper(words string) []byte {
	return pdfOf("<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		stream("BT /F1 48 Tf 60 85 Td ("+words+") Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
}

func stream(text string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text)
}

// pdfOf writes these objects behind the first one, which leads to the pages in the second.
func pdfOf(objects ...string) []byte {
	var b bytes.Buffer
	var at []int
	b.WriteString("%PDF-1.4\n")
	for _, text := range append([]string{"<< /Type /Catalog /Pages 2 0 R >>"}, objects...) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), text)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, a := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", a)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return b.Bytes()
}
