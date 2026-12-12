package main

import (
	"context"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const productDirName = product.DirName

func configureProduct()        { product.Configure(product.DefaultConfigDir()) }
func productConfigDir() string { return product.DefaultConfigDir() }

// Tests can inject a fixture archive through the existing capability seam.
var runtimeSource capability.AnomalySource

func (app *cliApp) openStore(ctx context.Context, writable bool) (string, func() error, error) {
	if runtimeSource.HistoryDB != "" {
		configureProduct()
		app.source = runtimeSource
		return "", func() error { return nil }, nil
	}
	session, closeStore, err := product.Open(ctx, product.Options{
		DataDir: app.dataDir, Writable: writable, NoStore: app.noStore,
	}, buildVersion)
	if err != nil {
		return "", nil, err
	}
	if session.Warning != "" && resolve.Preparing(ctx) {
		closeStore()
		return "", nil, fmt.Errorf("data prepare 不能写入行情库：%s", session.Warning)
	}
	app.session = session
	app.source = capability.AnomalySource{
		HistoryDB: session.ArchivePath, BoardsFile: session.BoardsPath, ArchiveDB: session.ArchiveDB,
		Standalone: true,
	}
	return session.Warning, closeStore, nil
}
