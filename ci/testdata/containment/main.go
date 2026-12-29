// The probe is compiled only from reviewed source in a disposable image.
package main

import (
	"os"
	"strings"
)

func unprivileged() bool {
	b, e := os.ReadFile("/proc/self/status")
	if e != nil || os.Geteuid() != 65532 || os.Getegid() != 65532 {
		return false
	}
	fields := map[string]string{}
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, found := strings.Cut(line, ":")
		if found {
			fields[k] = strings.TrimSpace(v)
		}
	}
	for _, key := range []string{"CapPrm", "CapEff", "CapBnd", "CapAmb"} {
		if fields[key] != "0000000000000000" {
			return false
		}
	}
	return fields["NoNewPrivs"] == "1" && fields["Seccomp"] == "2"
}
func main() {
	if !unprivileged() {
		os.Exit(1)
	}
}
