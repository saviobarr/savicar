// backupctl is the owner's tool for the encrypted backup service.
//
//	backupctl provision <tenant-id> [upload-url]   prints the .env lines for one workshop
//	backupctl decrypt <tenant-id> <in.zip.enc> <out.zip>
//
// Both need the master secret in the environment (the same value stored as the
// MASTER_SECRET secret of the upload Worker):
//
//	PowerShell:  $env:BACKUP_MASTER_SECRET = "..."
//	bash:        export BACKUP_MASTER_SECRET=...
//
// Run it with:  go run ./tools/backupctl provision minha-oficina
package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"regexp"

	"savicar-api/internal/infrastructure/backupcrypt"
)

var tenantRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,39}$`)

func usage() {
	fmt.Fprintln(os.Stderr, `uso:
  backupctl provision <tenant-id> [upload-url]
  backupctl decrypt   <tenant-id> <arquivo.zip.enc> <saida.zip>

tenant-id: 3 a 40 caracteres, letras minúsculas, números e hífen (ex.: oficina-do-carlos)
requer a variável de ambiente BACKUP_MASTER_SECRET`)
	os.Exit(2)
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "erro: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 3 {
		usage()
	}
	master := os.Getenv("BACKUP_MASTER_SECRET")
	if len(master) < 24 {
		fail("defina BACKUP_MASTER_SECRET com pelo menos 24 caracteres")
	}
	tenant := os.Args[2]
	if !tenantRe.MatchString(tenant) {
		fail("tenant-id inválido: use 3 a 40 caracteres entre a-z, 0-9 e hífen")
	}

	switch os.Args[1] {
	case "provision":
		url := "https://backup.savicar.com.br"
		if len(os.Args) > 3 {
			url = os.Args[3]
		}
		fmt.Println("# Cole no .env desta oficina (ao lado do executável)")
		fmt.Printf("BACKUP_UPLOAD_URL=%s\n", url)
		fmt.Printf("BACKUP_TENANT_ID=%s\n", tenant)
		fmt.Printf("BACKUP_UPLOAD_TOKEN=%s\n", backupcrypt.TenantToken(master, tenant))
		fmt.Printf("BACKUP_KEY=%s\n", base64.StdEncoding.EncodeToString(backupcrypt.TenantKey(master, tenant)))

	case "decrypt":
		if len(os.Args) != 5 {
			usage()
		}
		in, err := os.Open(os.Args[3])
		if err != nil {
			fail("%v", err)
		}
		defer in.Close()
		out, err := os.OpenFile(os.Args[4], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			fail("%v", err)
		}
		if err := backupcrypt.Decrypt(out, in, backupcrypt.TenantKey(master, tenant)); err != nil {
			out.Close()
			os.Remove(os.Args[4])
			fail("%v", err)
		}
		if err := out.Close(); err != nil {
			fail("%v", err)
		}
		fmt.Println("ok:", os.Args[4])

	default:
		usage()
	}
}
