package persistence

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	domain "savicar-api/internal/domain/backup"
	"strings"
	"time"
)

// Archive layout (zip):
//
//	manifest.json          {"version":1,"created_at":...,"tables":[{"name":...,"rows":N}]}
//	schema/<table>.sql     one CREATE TABLE statement
//	data/<table>.jsonl     line 1: {"table":...,"columns":[...],"binary":[idx...]}
//	                       next lines: JSON array with one value per column
//
// Every base table of the connected database is exported, so new modules are
// covered without touching this file.
const backupFormatVersion = 1

var (
	backupTableRe = regexp.MustCompile(`^[A-Za-z0-9_$]+$`)
	autoIncRe     = regexp.MustCompile(`AUTO_INCREMENT=(\d+)`)
)

type MySQLBackupDumper struct {
	db *sql.DB
}

func NewMySQLBackupDumper(db *sql.DB) *MySQLBackupDumper { return &MySQLBackupDumper{db: db} }

type backupManifest struct {
	Version   int                   `json:"version"`
	CreatedAt time.Time             `json:"created_at"`
	Tables    []backupManifestTable `json:"tables"`
}

type backupManifestTable struct {
	Name string `json:"name"`
	Rows int    `json:"rows"`
}

type backupTableHeader struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Binary  []int    `json:"binary,omitempty"`
}

func quoteIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

// ── Dump ──────────────────────────────────────────────────────────────────

func (d *MySQLBackupDumper) Dump(ctx context.Context, w io.Writer) error {
	// One repeatable-read transaction = every table is read from the same snapshot,
	// without locking the application while the backup runs.
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	tables, err := listBaseTables(ctx, tx)
	if err != nil {
		return err
	}

	zw := zip.NewWriter(w)
	manifest := backupManifest{Version: backupFormatVersion, CreatedAt: time.Now()}

	for _, t := range tables {
		ddl, err := showCreateTable(ctx, tx, t)
		if err != nil {
			return fmt.Errorf("schema %s: %w", t, err)
		}
		sw, err := zw.Create("schema/" + t + ".sql")
		if err != nil {
			return err
		}
		if _, err := io.WriteString(sw, ddl); err != nil {
			return err
		}

		dw, err := zw.Create("data/" + t + ".jsonl")
		if err != nil {
			return err
		}
		n, err := dumpTable(ctx, tx, t, dw)
		if err != nil {
			return fmt.Errorf("dados %s: %w", t, err)
		}
		manifest.Tables = append(manifest.Tables, backupManifestTable{Name: t, Rows: n})
	}

	mw, err := zw.Create("manifest.json")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(mw).Encode(manifest); err != nil {
		return err
	}
	return zw.Close()
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func listBaseTables(ctx context.Context, q queryer) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SHOW FULL TABLES WHERE Table_type = 'BASE TABLE'")
	if err != nil {
		return nil, fmt.Errorf("listar tabelas: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		if backupTableRe.MatchString(name) {
			out = append(out, name)
		}
	}
	return out, rows.Err()
}

func showCreateTable(ctx context.Context, q queryer, table string) (string, error) {
	rows, err := q.QueryContext(ctx, "SHOW CREATE TABLE "+quoteIdent(table))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", errors.New("sem resultado")
	}
	var name, ddl string
	if err := rows.Scan(&name, &ddl); err != nil {
		return "", err
	}
	const prefix = "CREATE TABLE "
	if strings.HasPrefix(ddl, prefix) {
		ddl = "CREATE TABLE IF NOT EXISTS " + ddl[len(prefix):]
	}
	return ddl, rows.Err()
}

func isBinaryType(t string) bool {
	switch t {
	case "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB", "BINARY", "VARBINARY", "BIT", "GEOMETRY":
		return true
	}
	return false
}

func isNumericType(t string) bool {
	switch t {
	case "INT", "TINYINT", "SMALLINT", "MEDIUMINT", "BIGINT", "DECIMAL", "NUMERIC", "FLOAT", "DOUBLE", "YEAR":
		return true
	}
	return false
}

func dumpTable(ctx context.Context, q queryer, table string, w io.Writer) (int, error) {
	rows, err := q.QueryContext(ctx, "SELECT * FROM "+quoteIdent(table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	cts, err := rows.ColumnTypes()
	if err != nil {
		return 0, err
	}
	types := make([]string, len(cts))
	hdr := backupTableHeader{Table: table, Columns: cols}
	for i, ct := range cts {
		types[i] = strings.TrimPrefix(strings.ToUpper(ct.DatabaseTypeName()), "UNSIGNED ")
		if isBinaryType(types[i]) {
			hdr.Binary = append(hdr.Binary, i)
		}
	}

	bw := bufio.NewWriterSize(w, 256*1024)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(hdr); err != nil {
		return 0, err
	}

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	n := 0
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		line := make([]any, len(cols))
		for i, v := range vals {
			line[i] = encodeBackupValue(v, types[i])
		}
		if err := enc.Encode(line); err != nil {
			return n, err
		}
		n++
		if n%2000 == 0 {
			if err := ctx.Err(); err != nil {
				return n, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}

func encodeBackupValue(v any, typ string) any {
	switch x := v.(type) {
	case nil:
		return nil
	case time.Time:
		if x.IsZero() {
			if typ == "DATE" {
				return "0000-00-00"
			}
			return "0000-00-00 00:00:00"
		}
		if typ == "DATE" {
			return x.Format("2006-01-02")
		}
		return x.Format("2006-01-02 15:04:05.999999")
	case bool:
		if x {
			return 1
		}
		return 0
	case []byte:
		if isBinaryType(typ) {
			return base64.StdEncoding.EncodeToString(x)
		}
		if isNumericType(typ) && json.Valid(x) && len(x) > 0 && (x[0] == '-' || (x[0] >= '0' && x[0] <= '9')) {
			return json.RawMessage(bytes.Clone(x)) // exact decimals, no float rounding
		}
		return string(x)
	default:
		return x // int64, float64, string
	}
}

// ── Restore ───────────────────────────────────────────────────────────────

func (d *MySQLBackupDumper) Validate(r io.ReaderAt, size int64) error {
	_, _, err := openArchive(r, size)
	return err
}

func openArchive(r io.ReaderAt, size int64) (map[string]*zip.File, backupManifest, error) {
	var manifest backupManifest
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, manifest, fmt.Errorf("%w: %v", domain.ErrInvalidArchive, err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	mf, ok := files["manifest.json"]
	if !ok {
		return nil, manifest, fmt.Errorf("%w: manifest.json ausente", domain.ErrInvalidArchive)
	}
	if err := readZipJSON(mf, &manifest); err != nil {
		return nil, manifest, fmt.Errorf("%w: manifest: %v", domain.ErrInvalidArchive, err)
	}
	if manifest.Version != backupFormatVersion {
		return nil, manifest, fmt.Errorf("%w: versão %d não suportada", domain.ErrInvalidArchive, manifest.Version)
	}
	for _, t := range manifest.Tables {
		if backupTableRe.MatchString(t.Name) && files["data/"+t.Name+".jsonl"] == nil {
			return nil, manifest, fmt.Errorf("%w: dados da tabela %s ausentes", domain.ErrInvalidArchive, t.Name)
		}
	}
	return files, manifest, nil
}

func (d *MySQLBackupDumper) Restore(ctx context.Context, r io.ReaderAt, size int64) error {
	files, manifest, err := openArchive(r, size)
	if err != nil {
		return err
	}

	conn, err := d.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SET FOREIGN_KEY_CHECKS=1")
		conn.Close()
	}()
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=0"); err != nil {
		return err
	}
	// Keep explicit 0 ids as they are instead of generating new ones.
	if _, err := conn.ExecContext(ctx, "SET SESSION sql_mode = CONCAT(@@sql_mode, ',NO_AUTO_VALUE_ON_ZERO')"); err != nil {
		return err
	}

	// Tables missing on this machine (fresh install) are created from the archive.
	autoInc := map[string]string{}
	for _, t := range manifest.Tables {
		if !backupTableRe.MatchString(t.Name) {
			continue
		}
		sf, ok := files["schema/"+t.Name+".sql"]
		if !ok {
			continue
		}
		ddl, err := readZipString(sf)
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("criar tabela %s: %w", t.Name, err)
		}
		if m := autoIncRe.FindStringSubmatch(ddl); m != nil {
			autoInc[t.Name] = m[1]
		}
	}

	for _, t := range manifest.Tables {
		if !backupTableRe.MatchString(t.Name) {
			continue
		}
		df, ok := files["data/"+t.Name+".jsonl"]
		if !ok {
			return fmt.Errorf("dados da tabela %s ausentes no backup", t.Name)
		}
		if err := restoreTable(ctx, conn, df, t.Name); err != nil {
			return fmt.Errorf("restaurar %s: %w", t.Name, err)
		}
		// Keep the id counter of the original so ids of deleted rows are never reused.
		if n, ok := autoInc[t.Name]; ok {
			if _, err := conn.ExecContext(ctx, "ALTER TABLE "+quoteIdent(t.Name)+" AUTO_INCREMENT = "+n); err != nil {
				return fmt.Errorf("auto_increment %s: %w", t.Name, err)
			}
		}
	}
	return nil
}

func readZipJSON(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return json.NewDecoder(rc).Decode(v)
}

func readZipString(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	return string(b), err
}

func restoreTable(ctx context.Context, conn *sql.Conn, f *zip.File, table string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	br := bufio.NewReaderSize(rc, 256*1024)

	line, err := br.ReadBytes('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
		return fmt.Errorf("cabeçalho: %w", err)
	}
	var hdr backupTableHeader
	if err := json.Unmarshal(line, &hdr); err != nil {
		return fmt.Errorf("cabeçalho: %w", err)
	}
	if hdr.Table != table {
		return fmt.Errorf("cabeçalho de %q não corresponde à tabela", hdr.Table)
	}

	// Only columns that still exist in this database are restored (older backup
	// into a newer schema, or the opposite, keeps working).
	existing, err := tableColumns(ctx, conn, table)
	if err != nil {
		return err
	}
	var idx []int
	var colNames []string
	for i, c := range hdr.Columns {
		if existing[strings.ToLower(c)] {
			idx = append(idx, i)
			colNames = append(colNames, quoteIdent(c))
		}
	}
	if len(idx) == 0 {
		return nil
	}
	isBin := map[int]bool{}
	for _, i := range hdr.Binary {
		isBin[i] = true
	}

	// TRUNCATE is DDL (implicit commit), so run it before the data transaction.
	if _, err := conn.ExecContext(ctx, "TRUNCATE TABLE "+quoteIdent(table)); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rowPH := "(" + strings.TrimSuffix(strings.Repeat("?,", len(idx)), ",") + ")"
	insertHead := "INSERT INTO " + quoteIdent(table) + " (" + strings.Join(colNames, ",") + ") VALUES "
	maxRows := 60000 / len(idx)
	if maxRows > 200 {
		maxRows = 200
	}

	var args []any
	var nRows, nBytes int
	flush := func() error {
		if nRows == 0 {
			return nil
		}
		q := insertHead + strings.TrimSuffix(strings.Repeat(rowPH+",", nRows), ",")
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
		args, nRows, nBytes = args[:0], 0, 0
		return nil
	}

	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var raw []json.RawMessage
			if jerr := json.Unmarshal(line, &raw); jerr != nil {
				return fmt.Errorf("linha inválida: %w", jerr)
			}
			if len(raw) != len(hdr.Columns) {
				return fmt.Errorf("linha com %d colunas, esperado %d", len(raw), len(hdr.Columns))
			}
			for _, i := range idx {
				v, derr := decodeBackupValue(raw[i], isBin[i])
				if derr != nil {
					return derr
				}
				args = append(args, v)
			}
			nRows++
			nBytes += len(line)
			if nRows >= maxRows || nBytes > 2<<20 {
				if ferr := flush(); ferr != nil {
					return ferr
				}
				if cerr := ctx.Err(); cerr != nil {
					return cerr
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return tx.Commit()
}

func tableColumns(ctx context.Context, conn *sql.Conn, table string) (map[string]bool, error) {
	rows, err := conn.QueryContext(ctx, "SELECT * FROM "+quoteIdent(table)+" LIMIT 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(cols))
	for _, c := range cols {
		m[strings.ToLower(c)] = true
	}
	return m, nil
}

func decodeBackupValue(raw json.RawMessage, binary bool) (any, error) {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 || string(s) == "null" {
		return nil, nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(s, &str); err != nil {
			return nil, err
		}
		if binary {
			return base64.StdEncoding.DecodeString(str)
		}
		return str, nil
	}
	return string(s), nil // number: MySQL converts from its text form
}
