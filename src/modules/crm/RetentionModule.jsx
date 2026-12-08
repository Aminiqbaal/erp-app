import React, { useState, useEffect } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, fmtTime, rupiah } from '../procurement/procShared';
import { Kpi, CrmBadge, PROGRAM, api, btn, pctTxt, todayStr, addDaysStr } from './crmShared';

const RESP = { positive: 'Positif', neutral: 'Netral', negative: 'Negatif' };
const OUTCOME = { retained: 'Dipertahankan (retained)', churned: 'Berhenti (churned)', cancelled: 'Dibatalkan', pending: 'Belum ada hasil' };
const blankPlan = (c) => ({ customerId: c?.id || '', customerName: c ? `${c.code} — ${c.name}` : '', ownerName: c?.salesName || '', program: 'call', offer: '', dueDate: addDaysStr(todayStr(), 7), notes: '' });

// 8.6 Customer Retention
export default function RetentionModule() {
  const [tab, setTab] = useState('risk');
  const [msg, setMsg] = useState(null);
  const [plan, setPlan] = useState(null);
  const [reloadKey, setReloadKey] = useState(0);
  const ok = (text) => { setMsg({ type: 'ok', text }); setReloadKey((k) => k + 1); };
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="retention-module">
      <h2 style={{ marginTop: 0 }}>🔄 Customer Retention</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Identifikasi pelanggan yang berisiko berhenti bertransaksi dari histori pembelian, keluhan, retur, dan interaksi; susun rencana retensi dan pantau pembelian ulang serta hasilnya.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['risk', 'Pelanggan Berisiko'], ['plans', 'Rencana Retensi'], ['report', 'Laporan Retensi']]} value={tab} onChange={setTab} />
      {tab === 'risk' && <Risk key={reloadKey} bad={bad} onPlan={(c) => setPlan(blankPlan(c))} />}
      {tab === 'plans' && <Plans key={reloadKey} ok={ok} bad={bad} />}
      {tab === 'report' && <Report key={reloadKey} bad={bad} />}
      {plan && (
        <Modal title={`Rencana retensi — ${plan.customerName}`} onClose={() => setPlan(null)} width={640}>
          <Grid>
            <FormField label="Account manager *" basis="45%"><input value={plan.ownerName} onChange={(e) => setPlan({ ...plan, ownerName: e.target.value })} style={inputStyle} data-testid="pl-owner" /></FormField>
            <FormField label="Program *" basis="45%"><select value={plan.program} onChange={(e) => setPlan({ ...plan, program: e.target.value })} style={inputStyle} data-testid="pl-program">{Object.entries(PROGRAM).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Solusi / penawaran *" basis="100%"><textarea value={plan.offer} onChange={(e) => setPlan({ ...plan, offer: e.target.value })} style={{ ...inputStyle, minHeight: '60px' }} data-testid="pl-offer" /></FormField>
            <FormField label="Tenggat tindak lanjut *" basis="30%"><input type="date" value={plan.dueDate} onChange={(e) => setPlan({ ...plan, dueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="60%"><input value={plan.notes} onChange={(e) => setPlan({ ...plan, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button style={btn('#28a745')} data-testid="save-plan" disabled={!plan.ownerName.trim() || !plan.offer.trim()} onClick={async () => { try { await api.post('/crm/retention/plans', { customerId: plan.customerId, ownerName: plan.ownerName, program: plan.program, offer: plan.offer, dueDate: plan.dueDate, notes: plan.notes }); setPlan(null); ok('Rencana retensi dibuat.'); setTab('plans'); } catch (e) { bad(e.message); } }}>Simpan rencana</button>
        </Modal>
      )}
    </div>
  );
}

function Risk({ bad, onPlan }) {
  const [res, setRes] = useState(null);
  const [lv, setLv] = useState('');
  useEffect(() => { api.get('/crm/retention/overview').then(setRes).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!res) return <p>Memuat…</p>;
  const rows = res.customers.filter((c) => (!lv ? c.level !== 'low' && c.level !== 'new' : c.level === lv));
  return (
    <div>
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
        <Kpi testid="rt-high" label="Risiko tinggi" value={res.levels.high || 0} tone="#fff4f4" sub={`${res.churned} churn`} />
        <Kpi testid="rt-medium" label="Risiko sedang" value={res.levels.medium || 0} />
        <Kpi testid="rt-atrisk" label="Nilai 12 bln pelanggan berisiko" value={rupiah(res.atRiskRevenue)} />
        <Kpi testid="rt-repurchase" label="Tingkat pembelian ulang" value={pctTxt(res.repurchaseRate)} sub={`${res.customersWithOrders12m} pelanggan bertransaksi 12 bln`} />
        <Kpi testid="rt-change" label="Nilai pembelian vs 12 bln sebelumnya" value={pctTxt(res.revenueChangePct)} sub={`${rupiah(res.revenue12m)} vs ${rupiah(res.revenuePrev12m)}`} />
      </div>
      <select value={lv} onChange={(e) => setLv(e.target.value)} style={{ ...inputStyle, width: '240px', marginBottom: '8px' }} data-testid="rt-level"><option value="">Berisiko (tinggi + sedang)</option><option value="high">Hanya tinggi</option><option value="medium">Hanya sedang</option><option value="low">Rendah</option><option value="new">Belum bertransaksi</option></select>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle} data-testid="risk-table">
          <thead><tr><th style={headCell}>Pelanggan</th><th style={headCell}>Risiko</th><th style={headCell}>Alasan</th><th style={headCell}>Pembelian terakhir</th><th style={headCell}>Nilai 12 bln</th><th style={headCell}>Perubahan</th><th style={headCell}>Keluhan terbuka</th><th style={headCell} /></tr></thead>
          <tbody>
            {rows.map((c) => (
              <tr key={c.id} data-testid={`risk-row-${c.name}`}>
                <td style={cell}><b>{c.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{c.code} · {c.salesName || 'tanpa sales'}</div></td>
                <td style={cell}><CrmBadge status={c.level} /> {c.score}{c.churned ? <div style={{ fontSize: '11px', color: '#a71d2a', fontWeight: 'bold' }}>CHURN</div> : null}</td>
                <td style={{ ...cell, fontSize: '12px' }}>{(c.reasons || []).map((r, i) => <div key={i}>• {r}</div>)}</td>
                <td style={cell}>{c.lastOrder ? `${fmtDate(c.lastOrder)} (${c.daysSince} hr)` : '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(c.rev12)}</td>
                <td style={{ ...cell, color: c.changePct < 0 ? '#a71d2a' : '#155724' }}>{c.revPrev > 0 ? pctTxt(c.changePct) : '-'}</td><td style={cell}>{c.openTickets}</td>
                <td style={cell}>{c.planNumber ? <span style={{ fontSize: '12px' }}>Rencana {c.planNumber}</span> : <button onClick={() => onPlan(c)} style={btn('#28a745')} data-testid={`plan-${c.name}`}>Buat rencana</button>}</td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td style={cell} colSpan={8}>Tidak ada pelanggan pada kategori ini.</td></tr>}
          </tbody>
        </table>
      </div>
      <p style={{ fontSize: '12px', color: '#777' }}>Skor dihitung dari lamanya tidak membeli, pola pembelian, penurunan nilai 12 bulan, keluhan, interaksi terakhir, dan retur. Ambang diatur di Sales Pipeline → Pengaturan CRM.</p>
    </div>
  );
}

function Plans({ ok, bad }) {
  const { data: plans, reload, loading } = useData('/crm/retention/plans');
  const [detail, setDetail] = useState(null);
  const [dlg, setDlg] = useState(null);
  const [busy, setBusy] = useState(false);
  const cur = detail && (plans.find((p) => p.id === detail.id) || detail);
  const today = todayStr();
  const post = async (p, path, body, text) => { setBusy(true); try { await api.post(`/crm/retention/plans/${p.id}/${path}`, body); ok(text); setDlg(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async (p) => { if (!window.confirm(`Hapus ${p.planNumber}?`)) return; try { await api.del(`/crm/retention/plans/${p.id}`); ok('Rencana dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  const act = (p) => ['planned', 'in_progress'].includes(p.status);
  return (
    <div>
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No.</th><th style={headCell}>Pelanggan</th><th style={headCell}>Risiko awal</th><th style={headCell}>Program</th><th style={headCell}>PIC</th><th style={headCell}>Tenggat</th><th style={headCell}>Status</th><th style={headCell}>Hasil</th><th style={headCell} /></tr></thead>
            <tbody>
              {plans.map((p) => (
                <tr key={p.id} data-testid={`plan-row-${p.customerName}`}>
                  <td style={cell}><b>{p.planNumber}</b></td><td style={cell}>{p.customerName}</td><td style={cell}><CrmBadge status={p.riskLevel} /> {p.riskScore}</td><td style={cell}>{PROGRAM[p.program]}</td><td style={cell}>{p.ownerName}</td>
                  <td style={{ ...cell, color: act(p) && p.dueDate < today ? '#a71d2a' : undefined }}>{fmtDate(p.dueDate)}</td><td style={cell}><CrmBadge status={p.status} /></td><td style={cell}>{OUTCOME[p.outcome]}</td>
                  <td style={cell}><button onClick={() => setDetail(p)} style={btn('#17a2b8')} data-testid={`plan-open-${p.customerName}`}>Buka</button></td>
                </tr>
              ))}
              {plans.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada rencana retensi — buat dari tab Pelanggan Berisiko.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      {cur && (
        <Modal title={`${cur.planNumber} — ${cur.customerName}`} onClose={() => setDetail(null)} width={780}>
          <Grid>
            <KV label="Status"><CrmBadge status={cur.status} /></KV><KV label="Hasil">{OUTCOME[cur.outcome]}</KV><KV label="Program">{PROGRAM[cur.program]}</KV><KV label="PIC">{cur.ownerName}</KV><KV label="Tenggat">{fmtDate(cur.dueDate)}</KV>
            <KV label="Baseline">{`nilai 12 bln ${rupiah(cur.baselineRev12)} · beli terakhir ${cur.baselineLastOrder ? fmtDate(cur.baselineLastOrder) : '-'}`}</KV>
          </Grid>
          <p style={{ fontSize: '13px' }}><b>Alasan risiko ({cur.riskLevel}, skor {cur.riskScore}):</b> {(cur.riskReasons || []).join('; ') || '-'}</p>
          <p style={{ fontSize: '13px' }}><b>Solusi / penawaran:</b> {cur.offer}{cur.notes ? ` — ${cur.notes}` : ''}</p>
          {cur.resultNote && <p style={{ fontSize: '13px' }}><b>Hasil:</b> {cur.resultNote}</p>}
          {(cur.followups || []).length > 0 && <div><b>Tindak lanjut</b>{cur.followups.map((f, i) => <div key={i} style={{ fontSize: '12px', borderBottom: '1px solid #eee', padding: '3px 0' }}>{fmtTime(f.at)} — {f.by} ({RESP[f.response]}): {f.note}</div>)}</div>}
          <div style={{ margin: '10px 0' }}>
            {act(cur) && <button onClick={() => setDlg({ kind: 'fu', p: cur, note: '', response: 'positive' })} style={btn('#17a2b8')} data-testid="plan-followup">Catat tindak lanjut</button>}
            {act(cur) && <button onClick={() => setDlg({ kind: 'done', p: cur, outcome: 'retained', note: '' })} style={btn('#28a745')} data-testid="plan-complete">Selesaikan</button>}
            {cur.status === 'planned' && <button onClick={() => del(cur)} style={btn('#dc3545')}>Hapus</button>}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}
      {dlg?.kind === 'fu' && (
        <Modal title={`Tindak lanjut ${dlg.p.planNumber}`} onClose={() => setDlg(null)} width={560}>
          <Grid>
            <FormField label="Respons pelanggan" basis="30%"><select value={dlg.response} onChange={(e) => setDlg({ ...dlg, response: e.target.value })} style={inputStyle} data-testid="fu-response">{Object.entries(RESP).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Catatan *" basis="65%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} data-testid="fu-note" /></FormField>
          </Grid>
          <button disabled={busy || !dlg.note.trim()} onClick={() => post(dlg.p, 'followup', { note: dlg.note, response: dlg.response }, 'Tindak lanjut dicatat.')} style={btn('#28a745')} data-testid="confirm-fu">Simpan</button>
        </Modal>
      )}
      {dlg?.kind === 'done' && (
        <Modal title={`Selesaikan ${dlg.p.planNumber}`} onClose={() => setDlg(null)} width={560}>
          <Grid>
            <FormField label="Hasil" basis="40%"><select value={dlg.outcome} onChange={(e) => setDlg({ ...dlg, outcome: e.target.value })} style={inputStyle} data-testid="done-outcome"><option value="retained">Dipertahankan</option><option value="churned">Berhenti</option><option value="cancelled">Batalkan rencana</option></select></FormField>
            <FormField label="Catatan hasil *" basis="55%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} data-testid="done-note" /></FormField>
          </Grid>
          <button disabled={busy || !dlg.note.trim()} onClick={() => post(dlg.p, 'complete', { outcome: dlg.outcome, note: dlg.note }, 'Rencana retensi diselesaikan.')} style={btn('#28a745')} data-testid="confirm-done">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Report({ bad }) {
  const [r, setR] = useState(null);
  useEffect(() => { api.get('/crm/retention/report').then(setR).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!r) return <p>Memuat…</p>;
  return (
    <div>
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
        <Kpi testid="rp-plans" label="Rencana retensi" value={r.plans} sub={`${r.done} selesai`} />
        <Kpi testid="rp-retained" label="Retained (dari yang selesai)" value={pctTxt(r.retainedRate)} sub={`${r.retained} retained · ${r.churned} churned`} />
        <Kpi testid="rp-repurchase" label="Membeli ulang setelah rencana" value={pctTxt(r.repurchaseRate)} sub={`${r.repurchased} dari ${r.plans}`} />
        <Kpi testid="rp-rev" label="Penjualan setelah rencana" value={rupiah(r.revenueAfter)} />
      </div>
      <table style={tableStyle} data-testid="program-table">
        <thead><tr><th style={headCell}>Program</th><th style={headCell}>Rencana</th><th style={headCell}>Selesai</th><th style={headCell}>Retained</th><th style={headCell}>Churned</th><th style={headCell}>Membeli ulang</th><th style={headCell}>Penjualan setelahnya</th></tr></thead>
        <tbody>
          {r.programs.map((p) => <tr key={p.program}><td style={cell}>{PROGRAM[p.program]}</td><td style={cell}>{p.plans}</td><td style={cell}>{p.done}</td><td style={cell}>{p.retained}</td><td style={cell}>{p.churned}</td><td style={cell}>{p.repurchased} ({pctTxt(p.repurchaseRate)})</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.revenueAfter)}</td></tr>)}
          {r.programs.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada data program.</td></tr>}
        </tbody>
      </table>
      <p style={{ fontSize: '12px', color: '#777' }}>"Membeli ulang" = pelanggan memiliki SO sah setelah tanggal rencana dibuat.</p>
    </div>
  );
}
