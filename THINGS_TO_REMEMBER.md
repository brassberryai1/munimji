# Things To Remember — MunimJi v2.1.0

1. **Exact UDF spelling is sacred:** Preserve `despatchtDestName` and `EnableDespatchtDest` (intentional extra `t`) across XML, SQLite, UI, and print templates. Never guess numeric `[System: UDF]` index numbers — run `/api/v2/tdl/scan` on the raw `.txt`/`.tdl` files.
2. **HTTP 200 does NOT mean Tally saved the voucher:** Always inspect `<CREATED>`, `<ALTERED>`, `<ERRORS>`, `<EXCEPTIONS>`, and `<LINEERROR>`.
3. **Never write from Mobile straight to TallyPrime:** Always land mobile drafts in `PC_PENDING` and require explicit owner approval + backup confirmation on PC.
4. **Code on GitHub, Data on Firebase Spark Free Tier:** Never commit `.env`, `serviceAccountKey.json`, `*.db`, Tally XML dumps, or API keys. Keep multi-year voucher archives in compressed FY shards to stay well under Spark read/write quotas.
5. **Tally sign convention:** Debit (`ISDEEMEDPOSITIVE=Yes`) is negative; Credit (`No`) is positive.
6. **Bank statement reconciliation guard:** Never auto-approve a bank statement unless `Opening + Total Credits - Total Debits == Closing` within `₹0.01` (`1` paise).
