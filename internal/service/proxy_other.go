//go:build !windows && !darwin

package service

import "net/url"

func systemProxy(target *url.URL) (*url.URL, error) {
	return nil, nil
}
