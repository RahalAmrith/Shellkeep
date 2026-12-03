package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"spikes/s1azcli/azcli"
)

func main() {
	p, err := azcli.Locate("")
	if err != nil {
		fmt.Println("locate:", err)
		os.Exit(1)
	}
	fmt.Println("az at:", p)
	i := &azcli.Issuer{R: azcli.ExecRunner{Path: p}}
	st, err := i.Status(context.Background())
	fmt.Printf("status: cli=%s ssh-ext=%s loggedIn=%v cloud=%s tenant=%s… err=%v\n", st.Version, st.SSHExt, st.LoggedIn, st.Cloud, st.TenantShort, err)
	t := time.Now()
	c, err := i.IssueCert(context.Background())
	if err != nil {
		fmt.Println("issue:", err)
		os.Exit(1)
	}
	fmt.Printf("cert issued in %v; principal set=%v; valid %v; renew at %v (in %v); type=%s\n", time.Since(t).Round(time.Millisecond), c.Principal() != "",
		time.Until(time.Unix(int64(c.Cert.ValidBefore), 0)).Round(time.Minute), azcli.RenewAt(c.Cert).Format("15:04"), time.Until(azcli.RenewAt(c.Cert)).Round(time.Minute), c.Signer.PublicKey().Type())
}
