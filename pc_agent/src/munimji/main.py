"""MunimJi v2.1.0 PC Agent CLI Entrypoint."""
from __future__ import annotations
import argparse
import json
import os
from pathlib import Path

from . import __version__
from .api_server import MunimJiService, make_stdlib_server
from .tdl_scanner import scan_tdl_folder, generate_helper_tdl

def main() -> None:
    parser = argparse.ArgumentParser(description="MunimJi v2.1.0 TallyPrime Sync Agent")
    parser.add_argument("--version", action="store_true", help="Print version and exit")
    parser.add_argument("--serve", action="store_true", help="Run local HTTP API bridge")
    parser.add_argument("--host", default=os.environ.get("MUNIMJI_HOST", "127.0.0.1"))
    parser.add_argument("--port", type=int, default=int(os.environ.get("MUNIMJI_PORT", "8787")))
    parser.add_argument("--data-dir", default=os.environ.get("MUNIMJI_DATA_DIR", "./data"))
    parser.add_argument("--scan-tdl", help="Scan a folder of .tdl/.txt files for UDFs")
    args = parser.parse_args()

    if args.version:
        print(f"MunimJi PC Agent v{__version__}")
        return

    if args.scan_tdl:
        res = scan_tdl_folder(args.scan_tdl)
        print(json.dumps(res, indent=2))
        Path("tdl_helpers").mkdir(exist_ok=True)
        Path("tdl_helpers/sync_udf_export.tdl").write_text(generate_helper_tdl(res["udfs"]), encoding="utf-8")
        return

    svc = MunimJiService(args.data_dir)
    srv = make_stdlib_server(args.host, args.port, svc)
    print(f"MunimJi v{__version__} listening on http://{args.host}:{args.port}")
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        srv.server_close()

if __name__ == "__main__":
    main()
