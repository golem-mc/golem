package main

import "strings"

var dyeColours = []string{
	"black_", "blue_", "brown_", "cyan_", "gray_", "green_",
	"light_blue_", "light_gray_", "lime_", "magenta_", "orange_",
	"pink_", "purple_", "red_", "white_", "yellow_",
}

var weatheringPrefixes = []string{"exposed_", "weathered_", "oxidized_"}

func copperPrefixes() []string {
	out := append([]string{""}, weatheringPrefixes...)
	out = append(out, "waxed_")
	for _, p := range weatheringPrefixes {
		out = append(out, "waxed_"+p)
	}
	return out
}

func matchParen(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func extractStatement(text string, start int) string {
	depth := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '(', '{':
			depth++
		case ')', '}':
			depth--
		case ';':
			if depth == 0 {
				return text[start:i]
			}
		}
	}
	return text[start:]
}

func statementAfter(text string, start, matchEnd int) string {
	end := strings.Index(text[start+1:], "public static final")
	if end == -1 {
		return text[start:min(len(text), matchEnd+500)]
	}
	return text[start : start+1+end]
}
