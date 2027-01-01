package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// job is one function that an agent has to write: what its comment asks for, a
// version that is right, and what both are tried with.
type job struct {
	name, about string
	right       func(string) string
	tries       []string
}

const (
	text  = "the cat sat on the mat"
	mixed = "Hello, World! It is 7 o'clock."
	rows  = "pear\napple\n\nfig\napple"
	nums  = "10 3 7 3 -2"
)

func each(f func(string) string) func(string) string { // word
	return func(s string) string {
		w := strings.Fields(s)
		for i := range w {
			w[i] = f(w[i])
		}
		return strings.Join(w, " ")
	}
}

func lines(f func([]string) []string) func(string) string {
	return func(s string) string { return strings.Join(f(strings.Split(s, "\n")), "\n") }
}

func numbers(s string) (n []int) {
	for _, w := range strings.Fields(s) {
		v, _ := strconv.Atoi(w)
		n = append(n, v)
	}
	return
}

func join(n []int) string { return strings.Trim(fmt.Sprint(n), "[]") }

func keep(f func(rune) bool) func(string) string {
	return func(s string) string {
		return strings.Map(func(r rune) rune {
			if f(r) {
				return r
			}
			return -1
		}, s)
	}
}

func count(f func(rune) bool) func(string) string {
	k := keep(f)
	return func(s string) string { return strconv.Itoa(len([]rune(k(s)))) }
}

func backwards(s string) string { r := []rune(s); slices.Reverse(r); return string(r) }

func vowel(r rune) bool { return strings.ContainsRune("aeiouAEIOU", r) }

func shift(by int) func(string) string {
	return func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return 'a' + (r-'a'+rune(by)+26)%26
			case r >= 'A' && r <= 'Z':
				return 'A' + (r-'A'+rune(by)+26)%26
			}
			return r
		}, s)
	}
}

func unique(l []string) (out []string) {
	for _, x := range l {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return
}

func sorted(l []string) []string { l = slices.Clone(l); slices.Sort(l); return l }

func capital(w string) string { return strings.ToUpper(w[:1]) + strings.ToLower(w[1:]) }

const words = "Words are separated by any white space, and the result joins them with one space."
const ints = "The text has whole numbers separated by white space, at least one."

// The text is plain ASCII in all of them.
var jobs = []job{
	{"backwords", "reverses the letters of every word and keeps the order of the words. " + words, each(backwards), []string{text, mixed, " a  bc "}},
	{"wordorder", "reverses the order of the words. " + words, func(s string) string { w := strings.Fields(s); slices.Reverse(w); return strings.Join(w, " ") }, []string{text, mixed, ""}},
	{"capitals", "makes the first letter of every word big and its other letters small. " + words, each(capital), []string{text, "hELLO big WORLD"}},
	{"swapcase", "makes big letters small and small letters big.", func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsUpper(r) {
				return unicode.ToLower(r)
			}
			return unicode.ToUpper(r)
		}, s)
	}, []string{text, mixed}},
	{"novowels", "removes the vowels a, e, i, o and u, big or small.", keep(func(r rune) bool { return !vowel(r) }), []string{text, mixed}},
	{"vowels", "counts the vowels a, e, i, o and u, big or small, and gives the number.", count(vowel), []string{text, mixed, ""}},
	{"digits", "keeps only the digits 0 to 9.", keep(unicode.IsDigit), []string{mixed, "a1b22", ""}},
	{"letters", "keeps only the letters a to z and A to Z.", keep(unicode.IsLetter), []string{mixed, text}},
	{"bigletters", "counts the letters A to Z and gives the number.", count(unicode.IsUpper), []string{mixed, text}},
	{"rot13", "moves every letter 13 places on in the alphabet, from z on to a. Big letters stay big. Everything else stays.", shift(13), []string{text, mixed}},
	{"caesar3", "moves every letter 3 places on in the alphabet, from z on to a. Big letters stay big. Everything else stays.", shift(3), []string{"xyz XYZ", mixed}},
	{"uncaesar3", "moves every letter 3 places back in the alphabet, from a on to z. Big letters stay big. Everything else stays.", shift(-3), []string{"abc ABC", mixed}},
	{"wordcount", "counts the words, separated by any white space, and gives the number.", func(s string) string { return strconv.Itoa(len(strings.Fields(s))) }, []string{text, " a  b ", ""}},
	{"longest", "gives the longest word, the first one if several are as long, and nothing if there is no word. Words are separated by white space.", func(s string) string {
		best := ""
		for _, w := range strings.Fields(s) {
			if len(w) > len(best) {
				best = w
			}
		}
		return best
	}, []string{text, mixed, ""}},
	{"shortest", "gives the shortest word, the first one if several are as short, and nothing if there is no word. Words are separated by white space.", func(s string) string {
		w := strings.Fields(s)
		if len(w) == 0 {
			return ""
		}
		return slices.MinFunc(w, func(a, b string) int { return len(a) - len(b) })
	}, []string{text, mixed, ""}},
	{"acronym", "gives the first letter of every word, made big, with nothing between them. Words are separated by white space.", func(s string) string {
		out := ""
		for _, w := range strings.Fields(s) {
			out += strings.ToUpper(w[:1])
		}
		return out
	}, []string{text, "portable network graphics"}},
	{"snake", "makes all letters small and joins the words with _. Words are separated by white space.", func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "_")) }, []string{"Hello Big World", " a  b "}},
	{"camel", "joins the words into one: the first all small, every other with a big first letter and the rest small. Words are separated by white space.", func(s string) string {
		out := ""
		for i, w := range strings.Fields(s) {
			if i == 0 {
				out += strings.ToLower(w)
			} else {
				out += capital(w)
			}
		}
		return out
	}, []string{"Hello big WORLD", text, ""}},
	{"slug", "makes all letters small, turns every run of characters that are neither a letter nor a digit into one -, and has no - at the start or the end.", func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), "-")
	}, []string{mixed, "  A -- b!"}},
	{"squeeze", "turns every run of the same character into one of it.", func(s string) string {
		return string(slices.Compact([]rune(s)))
	}, []string{"aaabbc  d", "Hello", ""}},
	{"runlength", "writes every run of the same character as its length and then the character, so aab becomes 2a1b.", func(s string) string {
		out := ""
		for i := 0; i < len(s); {
			j := i
			for j < len(s) && s[j] == s[i] {
				j++
			}
			out += strconv.Itoa(j-i) + s[i:i+1]
			i = j
		}
		return out
	}, []string{"aab", "Hello", ""}},
	{"palindrome", "says yes if the letters and digits read the same in both directions, big or small, and otherwise no. Everything else in the text does not count.", func(s string) string {
		k := strings.ToLower(keep(func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })(s))
		if k == backwards(k) {
			return "yes"
		}
		return "no"
	}, []string{"A man, a plan, a canal: Panama", text, ""}},
	{"anagramkey", "sorts the characters of the text by their byte value.", func(s string) string { b := []byte(s); slices.Sort(b); return string(b) }, []string{text, "Hello"}},
	{"linecount", "counts the lines and gives the number. Lines are separated by a line break, so a text without one has 1 line.", func(s string) string { return strconv.Itoa(strings.Count(s, "\n") + 1) }, []string{rows, "a", ""}},
	{"sortlines", "sorts the lines by their byte value. Lines are separated by a line break.", lines(sorted), []string{rows, "b\nA\na"}},
	{"uniquelines", "keeps only the first of lines that are equal. Lines are separated by a line break, and an empty one is a line like any other.", lines(unique), []string{rows, "a\n\nb\n\na"}},
	{"fliplines", "reverses the order of the lines. Lines are separated by a line break.", lines(func(l []string) []string { slices.Reverse(l); return l }), []string{rows, "a\nb"}},
	{"noblank", "removes the lines that are empty or have only spaces. Lines are separated by a line break.", lines(func(l []string) []string {
		return slices.DeleteFunc(l, func(x string) bool { return strings.TrimSpace(x) == "" })
	}), []string{rows, "a\n  \nb"}},
	{"numberlines", "puts the number of the line, a colon and a space in front of every line, beginning with 1. Lines are separated by a line break.", lines(func(l []string) []string {
		for i := range l {
			l[i] = fmt.Sprintf("%d: %s", i+1, l[i])
		}
		return l
	}), []string{rows, "a"}},
	{"indent", "puts two spaces in front of every line that is not empty. Lines are separated by a line break.", lines(func(l []string) []string {
		for i := range l {
			if l[i] != "" {
				l[i] = "  " + l[i]
			}
		}
		return l
	}), []string{rows, "a"}},
	{"quote", "puts > and a space in front of every line, also of an empty one. Lines are separated by a line break.", lines(func(l []string) []string {
		for i := range l {
			l[i] = "> " + l[i]
		}
		return l
	}), []string{rows, ""}},
	{"longestline", "gives the longest line, the first one if several are as long. Lines are separated by a line break.", func(s string) string {
		return slices.MaxFunc(strings.Split(s, "\n"), func(a, b string) int { return len(a) - len(b) })
	}, []string{rows, "ab\ncd"}},
	{"sum", "adds the numbers up. " + ints, func(s string) string {
		t := 0
		for _, n := range numbers(s) {
			t += n
		}
		return strconv.Itoa(t)
	}, []string{nums, "5"}},
	{"product", "multiplies the numbers. " + ints, func(s string) string {
		t := 1
		for _, n := range numbers(s) {
			t *= n
		}
		return strconv.Itoa(t)
	}, []string{nums, "5"}},
	{"largest", "gives the largest number. " + ints, func(s string) string { return strconv.Itoa(slices.Max(numbers(s))) }, []string{nums, "-5 -9"}},
	{"smallest", "gives the smallest number. " + ints, func(s string) string { return strconv.Itoa(slices.Min(numbers(s))) }, []string{nums, "5"}},
	{"sortnumbers", "sorts the numbers from small to large, with one space between them. " + ints, func(s string) string { n := numbers(s); slices.Sort(n); return join(n) }, []string{nums, "10 9"}},
	{"evens", "keeps the even numbers in their order, with one space between them. " + ints, func(s string) string {
		return join(slices.DeleteFunc(numbers(s), func(n int) bool { return n%2 != 0 }))
	}, []string{nums, "1 3"}},
	{"span", "gives the difference between the largest and the smallest number. " + ints, func(s string) string { n := numbers(s); return strconv.Itoa(slices.Max(n) - slices.Min(n)) }, []string{nums, "4"}},
	{"running", "gives the running totals: each number plus all before it, with one space between them. " + ints, func(s string) string {
		n := numbers(s)
		for i := range n[1:] {
			n[i+1] += n[i]
		}
		return join(n)
	}, []string{nums, "4"}},
	{"steps", "gives the differences from each number to the next, with one space between them, and nothing for a single number. " + ints, func(s string) string {
		n, d := numbers(s), []int{}
		for i := range n[1:] {
			d = append(d, n[i+1]-n[i])
		}
		return join(d)
	}, []string{nums, "4"}},
	{"binary", "writes the one whole number in the text, 0 or more, in base 2.", func(s string) string { n, _ := strconv.Atoi(s); return strconv.FormatInt(int64(n), 2) }, []string{"0", "10", "255"}},
	{"hex", "writes the one whole number in the text, 0 or more, in base 16 with small letters and nothing in front.", func(s string) string { n, _ := strconv.Atoi(s); return strconv.FormatInt(int64(n), 16) }, []string{"0", "10", "255"}},
	{"factorial", "gives the factorial of the one whole number in the text, which is 0 to 20.", func(s string) string {
		n, _ := strconv.Atoi(s)
		t := 1
		for i := 2; i <= n; i++ {
			t *= i
		}
		return strconv.Itoa(t)
	}, []string{"0", "5", "20"}},
	{"fibonacci", "gives the Fibonacci number at the place in the text, 0 to 90. Place 0 is 0, place 1 is 1.", func(s string) string {
		n, _ := strconv.Atoi(s)
		a, b := 0, 1
		for range n {
			a, b = b, a+b
		}
		return strconv.Itoa(a)
	}, []string{"0", "1", "10", "90"}},
	{"prime", "says yes if the one whole number in the text, 0 or more, is a prime, and otherwise no.", func(s string) string {
		n, _ := strconv.Atoi(s)
		for i := 2; i*i <= n; i++ {
			if n%i == 0 {
				return "no"
			}
		}
		if n < 2 {
			return "no"
		}
		return "yes"
	}, []string{"0", "1", "2", "49", "97"}},
	{"factors", "gives the prime factors of the one whole number in the text, 2 or more, from small to large with one space between them, each as often as it divides the number.", func(s string) string {
		n, _ := strconv.Atoi(s)
		f := []int{}
		for i := 2; n > 1; i++ {
			for ; n%i == 0; n /= i {
				f = append(f, i)
			}
		}
		return join(f)
	}, []string{"2", "12", "97", "360"}},
	{"collatz", "counts the steps from the one whole number in the text, 1 or more, down to 1. A step halves an even number, and makes three times plus one of an odd one.", func(s string) string {
		n, _ := strconv.Atoi(s)
		c := 0
		for ; n > 1; c++ {
			if n%2 == 0 {
				n /= 2
			} else {
				n = 3*n + 1
			}
		}
		return strconv.Itoa(c)
	}, []string{"1", "6", "27"}},
	{"roman", "writes the one whole number in the text, 1 to 3999, as a Roman number with big letters.", func(s string) string {
		n, _ := strconv.Atoi(s)
		out := ""
		v := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
		for i, l := range []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"} {
			for ; n >= v[i]; n -= v[i] {
				out += l
			}
		}
		return out
	}, []string{"4", "1994", "3999"}},
	{"thousands", "puts a comma between every three digits of the one whole number in the text, 0 or more, counted from the right.", func(s string) string {
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + "," + s[i:]
		}
		return s
	}, []string{"0", "999", "1000", "1234567"}},
	{"clock", "writes the seconds in the text, a whole number of 0 or more, as hours:minutes:seconds, each with at least two digits.", func(s string) string {
		n, _ := strconv.Atoi(s)
		return fmt.Sprintf("%02d:%02d:%02d", n/3600, n/60%60, n%60)
	}, []string{"0", "3661", "360000"}},
	{"leapyear", "says yes if the year in the text is a leap year in the Gregorian calendar, and otherwise no.", func(s string) string {
		n, _ := strconv.Atoi(s)
		if n%4 == 0 && (n%100 != 0 || n%400 == 0) {
			return "yes"
		}
		return "no"
	}, []string{"2023", "2024", "1900", "2000"}},
	{"brackets", "says yes if every bracket of the kinds (), [] and {} is closed in the right order, and otherwise no. Everything else in the text does not count.", func(s string) string {
		var open []rune
		for _, r := range s {
			switch r {
			case '(':
				open = append(open, ')')
			case '[':
				open = append(open, ']')
			case '{':
				open = append(open, '}')
			case ')', ']', '}':
				if len(open) == 0 || open[len(open)-1] != r {
					return "no"
				}
				open = open[:len(open)-1]
			}
		}
		if len(open) > 0 {
			return "no"
		}
		return "yes"
	}, []string{"a(b[c]{d})", "(]", "((", ")", ""}},
	{"mask", "turns every character except the last four into *. A text of four characters or fewer stays as it is.", func(s string) string {
		n := max(len(s)-4, 0)
		return strings.Repeat("*", n) + s[n:]
	}, []string{"4111111111111111", "abcd", "ab", "abcde"}},
	{"initials", "gives the first letter of every word, made big, each with a dot after it and one space between them. Words are separated by white space.", each(func(w string) string { return strings.ToUpper(w[:1]) + "." }), []string{"ada lovelace", text}},
	{"dedupewords", "keeps only the first of words that are equal. " + words, func(s string) string { return strings.Join(unique(strings.Fields(s)), " ") }, []string{text, "a a b"}},
	{"sortwords", "sorts the words by their byte value. " + words, func(s string) string { return strings.Join(sorted(strings.Fields(s)), " ") }, []string{text, "b A a"}},
	{"checksum", "adds the byte values of all characters and gives what is left after dividing by 256.", func(s string) string {
		t := 0
		for _, b := range []byte(s) {
			t += int(b)
		}
		return strconv.Itoa(t % 256)
	}, []string{text, "a", ""}},
	{"luhn", "says yes if the digits in the text pass the Luhn check, and otherwise no. The text has only digits, at least two.", func(s string) string {
		t := 0
		for i := range len(s) {
			d := int(s[len(s)-1-i] - '0')
			if i%2 == 1 {
				if d *= 2; d > 9 {
					d -= 9
				}
			}
			t += d
		}
		if t%10 == 0 {
			return "yes"
		}
		return "no"
	}, []string{"4111111111111111", "4111111111111112", "18", "79927398713"}},
	{"piglatin", "moves the letters before the first vowel (a, e, i, o, u) of every word to its end and adds ay. A word that begins with a vowel, or has none, only gets ay. The text has only small letters. " + words, each(func(w string) string {
		i := max(strings.IndexAny(w, "aeiou"), 0)
		return w[i:] + w[:i] + "ay"
	}), []string{text, "apple string dry"}},
}
