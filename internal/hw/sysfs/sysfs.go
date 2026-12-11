// Package sysfs reads and writes the small text files in /sys and
// /proc/device-tree.
package sysfs

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ReadString returns the file's content without surrounding whitespace or
// NUL bytes (device-tree strings end in a NUL).
func ReadString(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.Trim(string(b), " \t\r\n\x00"), nil
}

// ReadInt reads a decimal integer, such as a sysfs temperature.
func ReadInt(path string) (int, error) {
	s, err := ReadString(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	return n, nil
}

// ReadHexInt reads a hexadecimal integer with or without a 0x prefix, such
// as a HAT's product_id ("0x0132").
func ReadHexInt(path string) (int, error) {
	s, err := ReadString(path)
	if err != nil {
		return 0, err
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	n, err := strconv.ParseInt(s, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	return int(n), nil
}

// WriteInt writes a decimal integer to an existing file, such as a sysfs
// trip point. It never creates the file.
func WriteInt(path string, n int) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(strconv.Itoa(n) + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
