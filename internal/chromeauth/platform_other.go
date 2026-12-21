//go:build !windows

package chromeauth

import "fmt"

// DefaultChromeRoot 返回本机 Chrome User Data 目录
func DefaultChromeRoot() (string, error) {
	return "", fmt.Errorf("direct Chrome OAuth decryption is Windows-only; on macOS/Linux use --cdp 127.0.0.1:9222 or --cookie-file with --remote")
}

// Discover 只读列出本机 Chrome Google 账号
func Discover(string) ([]Account, error) {
	return nil, fmt.Errorf("direct Chrome OAuth decryption is Windows-only; on macOS/Linux use --cdp 127.0.0.1:9222 or --cookie-file with --remote")
}

func readProfileLanguage(string, string) (string, error) {
	return "", fmt.Errorf("direct Chrome OAuth decryption is Windows-only; on macOS/Linux use --cdp 127.0.0.1:9222 or --cookie-file with --remote")
}
