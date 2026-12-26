//go:build !windows

package main

import "errors"

func protect([]byte, bool) ([]byte, error) {
	return nil, errors.New("Сохранение входа доступно только в Windows")
}
