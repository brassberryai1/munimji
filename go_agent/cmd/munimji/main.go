package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/brassberrynine/munimji/go_agent/internal/api"
)

func main() {
	showVer := flag.Bool("version", false, "Print MunimJi Go agent version")
	addr := flag.String("addr", "127.0.0.1:8787", "HTTP listen address")
	dataDir := flag.String("data-dir", "./data", "Per-FY shard storage folder")
	cfgDir := flag.String("config-dir", "../config", "Config folder containing business_types_config.json and udf_registry.json")
	tdlDir := flag.String("tdl-dir", "./tdl_sources", "Folder containing custom .tdl/.txt files")
	tallyURL := flag.String("tally-url", "http://127.0.0.1:9000", "TallyPrime XML HTTP server URL")
	flag.Parse()

	if *showVer {
		fmt.Printf("MunimJi Go Backend v%s\n", api.Version)
		return
	}

	srv, err := api.NewServer(*dataDir, *cfgDir, *tdlDir, *tallyURL)
	if err != nil {
		log.Fatalf("init failed: %v", err)
	}
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("MunimJi Go Backend v%s listening on http://%s", api.Version, *addr)
	log.Fatal(httpSrv.ListenAndServe())
}
