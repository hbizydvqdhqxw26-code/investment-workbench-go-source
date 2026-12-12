//go:build !windows

package acpclient

func platformCommand(path string, args []string) (string, []string, error) {
	return path, args, nil
}
