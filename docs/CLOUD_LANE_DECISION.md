# Cloud Sync Lane Decision Guide (Munimji v2.0.0)

Both lanes keep 100% of source code on a private GitHub repository (`brassberrynine/spicehouse-tally-sync`, leaving `market-view` and `brassberry2` untouched) and target zero-cost free tiers.

| Option | How It Works | Pros | Trade-offs |
| --- | --- | --- | --- |
| **Lane A: Keep Current E2EE Drive + Pages (Built In)** | PC encrypts `data.enc` (PBKDF2-SHA256 + AES-256-CBC + HMAC-SHA256), serves phone via Wi-Fi or Google Drive inbox + GitHub Pages (`pages/`) | Already works with zero DB setup; maximum privacy; zero Firestore quota worries | Not instant real-time outside LAN; requires Drive for Desktop for remote inbox |
| **Lane B: Migrate to Firebase Spark (Auth + Firestore + Storage)** | Enable templates in `config/firestore.rules.template`, `config/storage.rules.template`, and `config/firebase.json.template`; store compressed `reports_snapshots` + `staging_vouchers` | Instant mobile-to-PC staging queue without Drive for Desktop; private auth-locked Storage bucket instead of public Pages ciphertext | Requires Firebase project setup + quota discipline (50K reads / 20K writes / 1 GiB Storage/day) |

Recommendation: Stay on **Lane A** while finishing live TallyPrime verification on your PC, then optionally add **Lane B** strictly for `staging_vouchers` and encrypted monthly shards in Firebase Storage.
