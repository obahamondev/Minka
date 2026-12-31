package pilot

import (
	"bytes"
	"context"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// ServiceMaterial records the difference between the candidate and the HTTP
// container. The independently tested handler is copied byte for byte. Only
// the listener, health command and termination adapter differ from main.go.
type ServiceMaterial struct {
	CandidateSource string `json:"candidate_source"`
	Handler         string `json:"handler"`
	Source          string `json:"service_source"`
	Path            string `json:"health_path"`
}

// ServiceSource accepts only the closed local grammar. It never reads a
// checkout, patch, issue description, model output, or supplied template.
func ServiceSource(p Plan) ([]byte, ServiceMaterial, error) {
	src, err := LocalSource(p)
	if err != nil {
		return nil, ServiceMaterial{}, err
	}
	i, j := bytes.Index(src, []byte("func routes() http.Handler {")), bytes.Index(src, []byte("\nfunc main() {"))
	if i < 0 || j <= i {
		return nil, ServiceMaterial{}, domain.ErrCorrupt
	}
	handler := src[i:j]
	c := p.Acceptance[0]
	path := strings.TrimPrefix(c.Request, "GET ")
	body := "{\"status\":\"" + c.Status + "\"}\n"
	adapter, err := format.Source([]byte(fmt.Sprintf(`//go:build linux && arm64

package main

import (
 "context"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "os"
 "os/signal"
 "runtime"
 "syscall"
 "time"
)

%s
func healthy() bool {
 client:=http.Client{
  Timeout:2*time.Second,
  Transport:&http.Transport{DisableKeepAlives:true, DisableCompression:true, MaxResponseHeaderBytes:4096},
  CheckRedirect:func(*http.Request,[]*http.Request) error{return http.ErrUseLastResponse},
 }
 res,err:=client.Get(%q)
 if err!=nil{return false}
 defer res.Body.Close()
 b,err:=io.ReadAll(io.LimitReader(res.Body,128))
 return err==nil && res.StatusCode==200 && res.Header.Get("Content-Type")=="application/json" &&
  res.Header.Get("Cache-Control")=="no-store" && string(b)==%q
}

func main(){
 if runtime.GOOS!="linux" || runtime.GOARCH!="arm64" || os.Geteuid()!=65532 || os.Getegid()!=65532 {os.Exit(2)}
 if len(os.Args)==2 && os.Args[1]=="check" {
  if !healthy(){os.Exit(1)}
  return
 }
 if len(os.Args)!=1 {os.Exit(2)}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
 defer stop()
 ln,err:=net.Listen("tcp4",":8080")
 if err!=nil {os.Exit(1)}
 srv:=&http.Server{Handler:routes(),ReadHeaderTimeout:2*time.Second,ReadTimeout:3*time.Second,WriteTimeout:3*time.Second,IdleTimeout:5*time.Second,MaxHeaderBytes:8192}
 done:=make(chan error,1)
 go func(){done<-srv.Serve(ln)}()
 select {
 case <-done: os.Exit(1)
 case <-ctx.Done():
  end,cancel:=context.WithTimeout(context.Background(),3*time.Second)
  defer cancel()
  if srv.Shutdown(end)!=nil || <-done!=http.ErrServerClosed {os.Exit(1)}
 }
}
`, handler, "http://127.0.0.1:8080"+path, body)))
	if err != nil || bytes.Count(adapter, handler) != 1 {
		return nil, ServiceMaterial{}, domain.ErrCorrupt
	}
	return adapter, ServiceMaterial{domain.Hash(src), domain.Hash(handler), domain.Hash(adapter), path}, nil
}

func (c *LocalCheckout) ServiceBinary(ctx context.Context, pin Candidate, p Plan) (Receipt, ServiceMaterial, []byte, error) {
	if err := c.verify(ctx, pin); err != nil {
		return Receipt{}, ServiceMaterial{}, nil, err
	}
	code, material, err := ServiceSource(p)
	if err != nil || material.CandidateSource != pin.Files["main.go"] {
		return Receipt{}, ServiceMaterial{}, nil, domain.ErrCorrupt
	}
	path := filepath.Join(c.r.Dir, "service_linux_arm64.go")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Receipt{}, ServiceMaterial{}, nil, err
	}
	_, writeErr := f.Write(code)
	if err = f.Close(); err != nil || writeErr != nil {
		return Receipt{}, ServiceMaterial{}, nil, domain.ErrCorrupt
	}
	args := []string{"build", "-p=2", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w -buildid=", "-o", "service", "service_linux_arm64.go"}
	rec, exe, err := c.staticARM(ctx, pin, args, "service", path, code)
	return rec, material, exe, err
}
