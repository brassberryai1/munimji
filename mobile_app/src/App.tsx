import React, { useEffect, useState } from 'react';
import { apiGet, apiPost, formatINR } from './lib/api';

type Tab = 'dashboard' | 'voucher' | 'staging' | 'reports' | 'brs' | 'tdl' | 'print';

interface Preset { id: string; name: string; category: string; default_hsn_sac: string; default_gst_rate_pct: number; recommended_udfs: string[]; summary: string; }
interface StagingItem { client_tx_id: string; company_name: string; status: string; voucher_type?: string; date?: string; total_paise?: number; party_ledger_name?: string; }
interface UDF { name: string; source_file: string; data_type: string; object_level: string; xml_tag: string; }

export default function App() {
  const [showSplash, setShowSplash] = useState(true);
  const [tab, setTab] = useState<Tab>('dashboard');
  const [presets, setPresets] = useState<Preset[]>([]);
  const [udfs, setUdfs] = useState<UDF[]>([]);
  const [staging, setStaging] = useState<StagingItem[]>([]);
  const [shards, setShards] = useState<Array<{ fy_label: string; voucher_count: number; status: string; sha256?: string }>>([]);
  const [statusMsg, setStatusMsg] = useState('Ready — PC Confirm Gate Active');
  const [pnl, setPnl] = useState<{ trading_account?: { sales_paise: number; purchases_paise: number; gross_profit_paise: number }; profit_and_loss?: { net_profit_paise: number }; balance_sheet?: { is_balanced: boolean } } | null>(null);
  const [gstr1, setGstr1] = useState<{ totals?: { taxable_paise: number; cgst_paise: number; sgst_paise: number; igst_paise: number; invoice_count: number }; is_portal_ready?: boolean } | null>(null);
  const [brsOut, setBrsOut] = useState<Record<string, unknown> | null>(null);
  const [csvText, setCsvText] = useState('Date,Narration,Ref,Debit,Credit,Balance\n2026-12-18,NEFT Buyer A,UTR123,,105000.00,205000.00\n2026-12-19,Freight Dalali,CHQ44,5000.00,,200000.00');
  const [selectedPreset, setSelectedPreset] = useState('spice_wholesale_trading');

  // Voucher draft form state (Spice House UDFs included verbatim)
  const [vchNo, setVchNo] = useState('SH/26-27/001');
  const [party, setParty] = useState('');
  const [taxableInr, setTaxableInr] = useState('100000');
  const [itemMarka, setItemMarka] = useState('');
  const [despatchThru, setDespatchThru] = useState('');
  const [despatchtDest, setDespatchtDest] = useState('');
  const [buyerCity, setBuyerCity] = useState('');
  const [freight, setFreight] = useState('0');
  const [backupOk, setBackupOk] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => setShowSplash(false), 1200);
    return () => clearTimeout(t);
  }, []);

  async function refreshAll() {
    try {
      const [p, u, st, sh, rep, g1] = await Promise.all([
        apiGet<{ presets: Preset[] }>('/api/v2/business-profiles'),
        apiGet<{ udfs: UDF[] }>('/api/v2/tdl/registry'),
        apiGet<{ items: StagingItem[] }>('/api/v2/staging'),
        apiGet<{ shards: Array<{ fy_label: string; voucher_count: number; status: string; sha256?: string }> }>('/api/v2/shards'),
        apiGet<typeof pnl>('/api/v2/reports/pnl-trading'),
        apiGet<typeof gstr1>('/api/v2/reports/gstr1'),
      ]);
      setPresets(p.presets || []);
      setUdfs(u.udfs || []);
      setStaging(st.items || []);
      setShards(sh.shards || []);
      setPnl(rep);
      setGstr1(g1);
      setStatusMsg(`Synced with MunimJi v2.1.0 • ${p.presets.length} presets • ${u.udfs.length} UDFs`);
    } catch {
      setStatusMsg('Offline cache mode — connect PC Agent on :8787 for live sync');
    }
  }

  useEffect(() => { void refreshAll(); }, []);

  async function submitVoucherDraft(e: React.FormEvent) {
    e.preventDefault();
    const taxablePaise = Math.round(Number(taxableInr || 0) * 100);
    const cgst = Math.floor(Math.round(taxablePaise * 0.05) / 2);
    const sgst = Math.round(taxablePaise * 0.05) - cgst;
    const total = taxablePaise + cgst + sgst;
    try {
      await apiPost('/api/v2/staging/submit', {
        company_name: 'Spice House',
        submit_for_pc_review: true,
        voucher: {
          date: '20261220',
          voucher_type: 'Sales',
          voucher_number: vchNo,
          party_ledger_name: party || 'Sundry Debtor',
          ledger_entries: [
            { ledger_name: party || 'Sundry Debtor', amount_paise: -total },
            { ledger_name: 'Sales - Black Pepper', amount_paise: taxablePaise },
            { ledger_name: 'CGST Output 2.5%', amount_paise: cgst },
            { ledger_name: 'SGST Output 2.5%', amount_paise: sgst },
          ],
          custom_udfs: {
            itemmarka: itemMarka,
            TDLFREIGHT: freight,
            despatchthroughName: despatchThru,
            despatchtDestName: despatchtDest,
            EIBuyercityname: buyerCity,
            OTSCustomizedFormat: 'SPICEHOUSE-A4-V2',
          },
        },
      });
      setStatusMsg(`Queued ${vchNo} as PC_PENDING (no direct Tally write!)`);
      setTab('staging');
      await refreshAll();
    } catch (err) {
      setStatusMsg(`Error: ${String(err)}`);
    }
  }

  async function confirmPush(clientTxId: string) {
    try {
      await apiPost('/api/v2/staging/confirm', {
        client_tx_id: clientTxId,
        owner_approved: true,
        backup_confirmed: backupOk,
      });
      setStatusMsg(`Confirmed & imported ${clientTxId} to TallyPrime`);
      await refreshAll();
    } catch (err) {
      setStatusMsg(`Gate blocked: ${String(err)}`);
    }
  }

  async function runBRS() {
    try {
      const res = await apiPost<Record<string, unknown>>('/api/v2/brs/reconcile', {
        account_name: 'HDFC Bank',
        csv_text: csvText,
      });
      setBrsOut(res);
      setStatusMsg('BRS statement parsed with exact int64 paise verification');
    } catch (err) {
      setStatusMsg(`BRS error: ${String(err)}`);
    }
  }

  if (showSplash) {
    return (
      <div className="min-h-screen flex flex-col items-center justify-center bg-[#050a14] p-6">
        <img src="/icons/splash-mascot.svg" alt="MunimJi Mascot" className="w-64 h-80 drop-shadow-2xl" />
        <p className="mt-4 text-xs tracking-widest uppercase text-[#e5ba4e]">Version 2.1.0 • Dark-Gold Fintech Edition</p>
      </div>
    );
  }

  const nav: Array<{ id: Tab; label: string }> = [
    { id: 'dashboard', label: 'Home' },
    { id: 'voucher', label: 'New Entry' },
    { id: 'staging', label: `Confirm (${staging.filter((s) => s.status === 'PC_PENDING').length})` },
    { id: 'reports', label: 'Reports' },
    { id: 'brs', label: 'BRS/OCR' },
    { id: 'tdl', label: 'TDL & Profiles' },
    { id: 'print', label: 'Print' },
  ];

  return (
    <div className="min-h-screen bg-[#071022] text-slate-100 pb-20">
      <header className="no-print sticky top-0 z-20 bg-[#0b1324]/95 border-b border-[#e5ba4e]/30 px-4 py-3 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <img src="/icons/icon-192.png" alt="MunimJi" className="w-10 h-10 rounded-xl border border-[#e5ba4e]/50" />
          <div>
            <h1 className="text-xl font-bold leading-none gold-text">
              Munim<span className="inline-block ml-0.5 rotate-6 text-[#f9e396] text-base">जी</span>
              <span className="ml-2 text-xs text-slate-400 font-normal">v2.1.0</span>
            </h1>
            <p className="text-[11px] text-slate-400 mt-1">{statusMsg}</p>
          </div>
        </div>
        <button onClick={() => void refreshAll()} className="gold-btn px-3 py-1.5 rounded-lg text-xs">Sync</button>
      </header>

      <nav className="no-print flex gap-1.5 overflow-x-auto px-4 py-2.5 bg-[#050a14]/70 border-b border-slate-800">
        {nav.map((n) => (
          <button
            key={n.id}
            onClick={() => setTab(n.id)}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold whitespace-nowrap transition ${
              tab === n.id ? 'gold-btn' : 'bg-[#0d1930] text-slate-300 border border-slate-700'
            }`}
          >
            {n.label}
          </button>
        ))}
      </nav>

      <main className="p-4 max-w-4xl mx-auto space-y-4">
        {tab === 'dashboard' && (
          <>
            <div className="grid grid-cols-2 gap-3">
              <div className="gold-card rounded-2xl p-4">
                <p className="text-[11px] uppercase text-slate-400">Sales (FY)</p>
                <p className="text-lg font-bold gold-text mt-1">{formatINR(pnl?.trading_account?.sales_paise || 0)}</p>
              </div>
              <div className="gold-card rounded-2xl p-4">
                <p className="text-[11px] uppercase text-slate-400">Gross Profit</p>
                <p className="text-lg font-bold text-emerald-300 mt-1">{formatINR(pnl?.trading_account?.gross_profit_paise || 0)}</p>
              </div>
              <div className="gold-card rounded-2xl p-4">
                <p className="text-[11px] uppercase text-slate-400">Pending PC Confirm</p>
                <p className="text-lg font-bold text-amber-300 mt-1">{staging.filter((s) => s.status === 'PC_PENDING').length}</p>
              </div>
              <div className="gold-card rounded-2xl p-4">
                <p className="text-[11px] uppercase text-slate-400">Custom UDFs / Presets</p>
                <p className="text-lg font-bold text-sky-300 mt-1">{udfs.length || 21} / {presets.length || 31}</p>
              </div>
            </div>
            <div className="gold-card rounded-2xl p-4 flex items-center justify-between">
              <div>
                <h2 className="font-semibold text-[#f9e396]">3D Sales vs Profit Snapshot</h2>
                <p className="text-xs text-slate-400 mt-0.5">Exact int64 paise math • Zero float rounding drift</p>
              </div>
              <svg viewBox="0 0 180 68" className="w-44 h-16">
                <rect x="12" y="18" width="22" height="44" rx="4" fill="#e5ba4e" />
                <rect x="44" y="30" width="22" height="32" rx="4" fill="#22c55e" />
                <rect x="76" y="10" width="22" height="52" rx="4" fill="#f6dc84" />
                <rect x="108" y="24" width="22" height="38" rx="4" fill="#38bdf8" />
                <rect x="140" y="6" width="22" height="56" rx="4" fill="#c79a2c" />
              </svg>
            </div>
          </>
        )}

        {tab === 'voucher' && (
          <form onSubmit={submitVoucherDraft} className="gold-card rounded-2xl p-4 space-y-3">
            <h2 className="font-bold text-[#f9e396]">New Sales Voucher → PC_PENDING Staging</h2>
            <p className="text-xs text-amber-300">Safety gate: Mobile entries never write straight to live TallyPrime.</p>
            <div className="grid grid-cols-2 gap-3 text-sm">
              <input value={vchNo} onChange={(e) => setVchNo(e.target.value)} placeholder="Voucher No" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={party} onChange={(e) => setParty(e.target.value)} placeholder="Party Ledger" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={taxableInr} onChange={(e) => setTaxableInr(e.target.value)} placeholder="Taxable Amount (₹)" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={itemMarka} onChange={(e) => setItemMarka(e.target.value)} placeholder="itemmarka" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={despatchThru} onChange={(e) => setDespatchThru(e.target.value)} placeholder="despatchthroughName" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={despatchtDest} onChange={(e) => setDespatchtDest(e.target.value)} placeholder="despatchtDestName" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={buyerCity} onChange={(e) => setBuyerCity(e.target.value)} placeholder="EIBuyercityname" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
              <input value={freight} onChange={(e) => setFreight(e.target.value)} placeholder="TDLFREIGHT" className="bg-[#071022] border border-slate-700 rounded-lg p-2" />
            </div>
            <button type="submit" className="gold-btn w-full py-2.5 rounded-xl text-sm">Queue for PC Approval</button>
          </form>
        )}

        {tab === 'staging' && (
          <div className="gold-card rounded-2xl p-4 space-y-3">
            <div className="flex items-center justify-between">
              <h2 className="font-bold text-[#f9e396]">Two-Phase PC Confirmation Queue</h2>
              <label className="text-xs flex items-center gap-1.5 text-amber-200">
                <input type="checkbox" checked={backupOk} onChange={(e) => setBackupOk(e.target.checked)} />
                Tally backup verified
              </label>
            </div>
            {staging.length === 0 && <p className="text-xs text-slate-400">No vouchers in staging queue.</p>}
            {staging.map((it) => (
              <div key={it.client_tx_id} className="bg-[#071022] border border-slate-700 rounded-xl p-3 flex items-center justify-between">
                <div>
                  <p className="text-sm font-semibold">{it.party_ledger_name || it.client_tx_id} • {formatINR(it.total_paise || 0)}</p>
                  <p className="text-xs text-slate-400">Status: <span className="text-[#e5ba4e]">{it.status}</span> • {it.date}</p>
                </div>
                {it.status === 'PC_PENDING' && (
                  <button onClick={() => void confirmPush(it.client_tx_id)} className="gold-btn px-3 py-1.5 rounded-lg text-xs">
                    Approve & Push
                  </button>
                )}
              </div>
            ))}
          </div>
        )}

        {tab === 'reports' && (
          <div className="space-y-3">
            <div className="gold-card rounded-2xl p-4">
              <h2 className="font-bold text-[#f9e396]">GSTR-1 Summary</h2>
              <p className="text-xs text-slate-300 mt-1">
                Invoices: {gstr1?.totals?.invoice_count || 0} • Taxable: {formatINR(gstr1?.totals?.taxable_paise || 0)} •
                CGST: {formatINR(gstr1?.totals?.cgst_paise || 0)} • SGST: {formatINR(gstr1?.totals?.sgst_paise || 0)} •
                IGST: {formatINR(gstr1?.totals?.igst_paise || 0)}
              </p>
            </div>
            <div className="gold-card rounded-2xl p-4">
              <h2 className="font-bold text-[#f9e396]">Trading / P&amp;L / Balance Sheet Check</h2>
              <p className="text-xs text-slate-300 mt-1">
                Net Profit: {formatINR(pnl?.profit_and_loss?.net_profit_paise || 0)} • BS Balanced: {pnl?.balance_sheet?.is_balanced ? 'YES ✓' : 'CHECK'}
              </p>
            </div>
          </div>
        )}

        {tab === 'brs' && (
          <div className="gold-card rounded-2xl p-4 space-y-3">
            <h2 className="font-bold text-[#f9e396]">Bank Reconciliation (BRS) &amp; SHA-256 Dedup</h2>
            <textarea rows={4} value={csvText} onChange={(e) => setCsvText(e.target.value)} className="w-full bg-[#071022] border border-slate-700 rounded-xl p-2 text-xs font-mono" />
            <button onClick={() => void runBRS()} className="gold-btn px-4 py-2 rounded-xl text-xs">Run Exact BRS Check</button>
            {brsOut && <pre className="bg-[#050a14] rounded-xl p-3 text-[11px] overflow-x-auto text-emerald-300">{JSON.stringify(brsOut, null, 2)}</pre>}
          </div>
        )}

        {tab === 'tdl' && (
          <div className="space-y-3">
            <div className="gold-card rounded-2xl p-4 space-y-2">
              <h2 className="font-bold text-[#f9e396]">Business Profile Engine (31 Presets)</h2>
              <select value={selectedPreset} onChange={(e) => setSelectedPreset(e.target.value)} className="w-full bg-[#071022] border border-slate-700 rounded-lg p-2 text-sm">
                {presets.map((p) => <option key={p.id} value={p.id}>{p.name} ({p.category} • HSN {p.default_hsn_sac})</option>)}
              </select>
            </div>
            <div className="gold-card rounded-2xl p-4">
              <h2 className="font-bold text-[#f9e396]">Exact Spice House UDF Registry ({udfs.length})</h2>
              <div className="mt-2 grid grid-cols-2 gap-1.5 text-xs">
                {udfs.map((u) => (
                  <div key={u.name} className="bg-[#071022] border border-slate-800 rounded-lg px-2 py-1.5">
                    <span className="text-[#f9e396] font-mono">{u.name}</span>
                    <span className="block text-[10px] text-slate-400">{u.source_file} • {u.object_level}</span>
                  </div>
                ))}
              </div>
            </div>
            <div className="gold-card rounded-2xl p-4">
              <h2 className="font-bold text-[#f9e396]">Per-FY Archive Shards ({shards.length})</h2>
              {shards.map((s) => (
                <p key={s.fy_label} className="text-xs text-slate-300 mt-1">{s.fy_label} — {s.voucher_count} vouchers ({s.status})</p>
              ))}
            </div>
          </div>
        )}

        {tab === 'print' && (
          <div className="gold-card rounded-2xl p-5 space-y-3">
            <h2 className="font-bold text-[#f9e396]">GST Invoice Preview (A4 / A5 / 80mm)</h2>
            <div className="bg-white text-slate-900 rounded-xl p-4 text-xs space-y-1">
              <p className="font-bold text-sm">Spice House — TAX INVOICE</p>
              <p>No: {vchNo} | Buyer: {party || 'Buyer'} | City: {buyerCity || '-'}</p>
              <p>Marka: {itemMarka || '-'} | Despatch Thru: {despatchThru || '-'} | Dest: {despatchtDest || '-'}</p>
              <p>Freight (TDLFREIGHT): ₹{freight} | Taxable: ₹{taxableInr}</p>
            </div>
            <button onClick={() => window.print()} className="no-print gold-btn px-4 py-2 rounded-xl text-xs">
              Print / Share PDF (Samsung Galaxy S26 &amp; PC)
            </button>
          </div>
        )}
      </main>
    </div>
  );
}
