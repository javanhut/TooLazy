//go:build !unix

package notice

func columns(uintptr) int { return 0 }
