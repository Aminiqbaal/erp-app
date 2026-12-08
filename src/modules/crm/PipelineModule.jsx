import React, { useState, useEffect } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, rupiah, normRole } from '../procurement/procShared';
import { Kpi, CrmBadge, STAGE, STAGES, LOST_REASON, CATEGORY, PRIORITY, api, btn, pctTxt, todayStr, addDaysStr, askNote } from './crmShared';

const blank = (me) => ({ name: '', customerId: '', accountName: '', stage: 'prospecting', value: 0, expectedClose: addDaysStr(todayStr(), 30), ownerName: me || '', nextStep: '', nextStepDate: '', notes: '', probabilityOverride: '' });

// 8.3 Sales Pipeline
export default function PipelineModule({ role }) {
  const r = normRole(role);
  const mgr = ['manager', 'admin', 'super_admin'].includes(r);
  const admin = ['admin', 'super_admin'].includes(r);
  const [tab, setTab] = useState('dash');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="pipeline-module">
      <h2 style={{ marginTop: 0 }}>📊 Sales Pipeline</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Pantau peluang dari tahap awal sampai penutupan. Nilai pipeline = nilai estimasi × probabilitas tahap; peluang won diteruskan ke proses penjualan (customer & quotation).</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['dash', 'Dashboard'], ['board', 'Peluang'], ...(admin ? [['settings', 'Pengaturan CRM']] : [])]} value={tab} onChange={setTab} />
      {tab === 'dash' && <Dashboard bad={bad} />}
      {tab === 'board' && <Board mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'settings' && <Settings ok={ok} bad={bad} />}
    </div>
  );
}

function Dashboard({ bad }) {
  const [owner, setOwner] = useState('');
  const [s, setS] = useState(null);
  const run = async (o) => { try { setS(await api.get(`/crm/pipeline/summary${o ? `?owner=${encodeURIComponent(o)}` : ''}`)); } catch (e) { bad(e.message); } };
  useEffect(() => { run(''); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!s) return <p>Memuat…</p>;
  const maxF = Math.max(1, ...s.funnel.map((f) => f.reached));
  return (
    <div>
      <div style={{ margin: '8px 0' }}>
        <input value={owner} onChange={(e) => setOwner(e.target.value)} placeholder="Filter PIC sales (nama persis)…" style={{ ...inputStyle, width: '260px' }} data-testid="pl-owner" />
        <button onClick={() => run(owner.trim())} style={btn('#28a745')} data-testid="pl-run">Terapkan</button>
      </div>
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '12px' }}>
        <Kpi testid="kpi-open" label="Peluang terbuka" value={s.openCount} sub={`nilai ${rupiah(s.openValue)}`} />
        <Kpi testid="kpi-weighted" label="Pipeline terbobot" value={rupiah(s.weightedValue)} sub="nilai × probabilitas" />
        <Kpi testid="kpi-winrate" label="Win rate (12 bln)" value={pctTxt(s.winRate)} sub={`${s.won12m} won · ${s.lost12m} lost · ${rupiah(s.wonValue12m)}`} />
        <Kpi testid="kpi-lead" label="Konversi lead → peluang" value={pctTxt(s.leadConversionRate)} sub={`${s.leadConverted} dari ${s.leadTotal} lead`} />
        <Kpi testid="kpi-cycle" label="Rata-rata siklus won" value={`${s.avgCycleDays} hari`} />
      </div>
      <Grid>
        <div style={{ flex: '1 1 380px' }}>
          <h4>Nilai per tahap</h4>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Tahap</th><th style={headCell}>Jumlah</th><th style={headCell}>Nilai</th><th style={headCell}>Terbobot</th></tr></thead>
            <tbody>{STAGES.map((k) => <tr key={k}><td style={cell}>{STAGE[k]}</td><td style={cell}>{s.stages[k].count}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(s.stages[k].value)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(s.stages[k].weighted)}</td></tr>)}</tbody>
          </table>
        </div>
        <div style={{ flex: '1 1 380px' }}>
          <h4>Funnel konversi antar tahap</h4>
          {s.funnel.map((f) => (
            <div key={f.stage} style={{ margin: '6px 0', fontSize: '13px' }} data-testid={`funnel-${f.stage}`}>
              {STAGE[f.stage]}: <b>{f.reached}</b>{f.conversionFromPrev ? ` (${pctTxt(f.conversionFromPrev)} dari tahap sebelumnya)` : ''}
              <div style={{ background: '#e9ecef', height: '10px', borderRadius: '5px' }}><div style={{ width: `${(f.reached / maxF) * 100}%`, background: '#d32f2f', height: '10px', borderRadius: '5px' }} /></div>
            </div>
          ))}
        </div>
      </Grid>
      <h4>Perkiraan penutupan per bulan (peluang terbuka)</h4>
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>Bulan</th><th style={headCell}>Peluang</th><th style={headCell}>Nilai</th><th style={headCell}>Terbobot</th></tr></thead>
        <tbody>{s.forecast.map((f) => <tr key={f.month}><td style={cell}>{f.month}</td><td style={cell}>{f.count}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(f.value)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(f.weighted)}</td></tr>)}{s.forecast.length === 0 && <tr><td style={cell} colSpan={4}>Belum ada peluang terbuka.</td></tr>}</tbody>
      </table>
      <h4>Hambatan: peluang macet / lewat perkiraan penutupan (batas {s.stalledDays} hari tanpa pembaruan)</h4>
      <table style={tableStyle} data-testid="stalled-table">
        <thead><tr><th style={headCell}>Peluang</th><th style={headCell}>PIC</th><th style={headCell}>Tahap</th><th style={headCell}>Nilai</th><th style={headCell}>Alasan</th></tr></thead>
        <tbody>{s.stalled.map((o) => <tr key={o.id}><td style={cell}>{o.oppNumber} — {o.name}</td><td style={cell}>{o.ownerName}</td><td style={cell}>{STAGE[o.stage]}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(o.value)}</td><td style={cell}>{o.reason}</td></tr>)}{s.stalled.length === 0 && <tr><td style={cell} colSpan={5}>Tidak ada peluang macet.</td></tr>}</tbody>
      </table>
      {Object.keys(s.lostReasons).length > 0 && <p style={{ fontSize: '13px' }}><b>Alasan kalah (12 bln):</b> {Object.entries(s.lostReasons).map(([k, v]) => `${LOST_REASON[k] || k}: ${v}`).join(' · ')}</p>}
    </div>
  );
}

function Board({ mgr, ok, bad }) {
  const { data: opps, reload, loading } = useData('/crm/opportunities');
  const { data: customers } = useData('/customers');
  const { data: quotations } = useData('/quotations');
  const [view, setView] = useState('open');
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [dlg, setDlg] = useState(null);
  const [busy, setBusy] = useState(false);
  const today = todayStr();
  const shown = opps.filter((o) => (view === 'open' ? o.status === 'open' : o.status === view));
  const open = (o) => setForm(o ? { ...blank(), ...o, probabilityOverride: o.probabilityOverridden ? o.probability : '' } : blank());
  const save = async () => {
    setBusy(true);
    const body = { ...form, value: Number(form.value || 0), probabilityOverride: form.probabilityOverride === '' ? null : Number(form.probabilityOverride) };
    try { if (form.id) await api.put(`/crm/opportunities/${form.id}`, body); else await api.post('/crm/opportunities', body); setForm(null); ok('Peluang disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const post = async (o, path, body, text) => { setBusy(true); try { await api.post(`/crm/opportunities/${o.id}/${path}`, body || {}); ok(text); setDlg(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async (o) => { if (!window.confirm(`Hapus ${o.oppNumber}?`)) return; try { await api.del(`/crm/opportunities/${o.id}`); ok('Peluang dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  const move = (o, stage) => { const n = askNote(`Pindahkan ke ${STAGE[stage]} — catatan (opsional, tekan OK):`, false); if (n !== null) post(o, 'stage', { stage, note: n }, `Peluang dipindah ke ${STAGE[stage]}.`); };

  const Card = ({ o }) => (
    <div style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px', margin: '6px 0', background: '#fff', borderLeft: `4px solid ${o.expectedClose < today ? '#dc3545' : '#17a2b8'}` }} data-testid={`opp-card-${o.oppNumber}`}>
      <div style={{ fontWeight: 'bold', fontSize: '13px' }}>{o.name}</div>
      <div style={{ fontSize: '12px', color: '#666' }}>{o.accountName} · {o.ownerName}</div>
      <div style={{ fontSize: '12px' }}>{rupiah(o.value)} × {o.probability}%</div>
      <div style={{ fontSize: '11px', color: o.expectedClose < today ? '#a71d2a' : '#777' }}>Tutup {fmtDate(o.expectedClose)}{o.risk ? ` · risiko ${o.risk}` : ''}</div>
      <button onClick={() => setDetail(o)} style={btn('#17a2b8')} data-testid={`opp-open-${o.oppNumber}`}>Buka</button>
    </div>
  );

  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-opp">+ Peluang baru</button>
      <select value={view} onChange={(e) => setView(e.target.value)} style={{ ...inputStyle, width: '200px', marginLeft: '8px' }} data-testid="opp-view"><option value="open">Terbuka (papan tahap)</option><option value="won">Won</option><option value="lost">Lost</option></select>
      {loading ? <p>Memuat…</p> : view === 'open' ? (
        <div style={{ display: 'flex', gap: '10px', marginTop: '10px', overflowX: 'auto' }}>
          {STAGES.map((st) => {
            const col = shown.filter((o) => o.stage === st);
            return (
              <div key={st} style={{ flex: '1 0 230px', background: '#f6f7f9', borderRadius: '8px', padding: '8px' }} data-testid={`col-${st}`}>
                <b>{STAGE[st]}</b> <span style={{ color: '#777', fontSize: '12px' }}>({col.length} · {rupiah(col.reduce((a, o) => a + (o.value || 0), 0))})</span>
                {col.map((o) => <Card key={o.id} o={o} />)}
              </div>
            );
          })}
        </div>
      ) : (
        <table style={{ ...tableStyle, marginTop: '10px' }}>
          <thead><tr><th style={headCell}>No.</th><th style={headCell}>Peluang</th><th style={headCell}>PIC</th><th style={headCell}>Nilai</th><th style={headCell}>Ditutup</th><th style={headCell}>{view === 'won' ? 'Customer' : 'Alasan'}</th><th style={headCell} /></tr></thead>
          <tbody>{shown.map((o) => <tr key={o.id}><td style={cell}>{o.oppNumber}</td><td style={cell}>{o.name}</td><td style={cell}>{o.ownerName}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(view === 'won' ? o.finalValue : o.value)}</td><td style={cell}>{fmtDate(o.closedDate)}</td><td style={cell}>{view === 'won' ? o.customerName : `${LOST_REASON[o.lostReason] || ''} ${o.lostNote || ''}`}</td><td style={cell}><button onClick={() => setDetail(o)} style={btn('#17a2b8')}>Detail</button></td></tr>)}{shown.length === 0 && <tr><td style={cell} colSpan={7}>Tidak ada data.</td></tr>}</tbody>
        </table>
      )}

      {form && (
        <Modal title={form.id ? `Ubah ${form.oppNumber}` : 'Peluang baru'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Nama peluang *" basis="45%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="opp-name" /></FormField>
            <FormField label="Customer" basis="35%"><select value={form.customerId} onChange={(e) => setForm({ ...form, customerId: e.target.value })} style={inputStyle} data-testid="opp-customer"><option value="">— prospek baru —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            {!form.customerId && <FormField label="Nama prospek *" basis="35%"><input value={form.accountName} onChange={(e) => setForm({ ...form, accountName: e.target.value })} style={inputStyle} data-testid="opp-account" /></FormField>}
            <FormField label="Tahap" basis="20%"><select value={form.stage} onChange={(e) => setForm({ ...form, stage: e.target.value })} style={inputStyle}>{STAGES.map((k) => <option key={k} value={k}>{STAGE[k]}</option>)}</select></FormField>
            <FormField label="Nilai estimasi (Rp)" basis="22%"><input type="number" min="0" value={form.value} onChange={(e) => setForm({ ...form, value: e.target.value })} style={inputStyle} data-testid="opp-value" /></FormField>
            <FormField label="Probabilitas (kosong = ikut tahap)" basis="24%"><input type="number" min="0" max="100" value={form.probabilityOverride} onChange={(e) => setForm({ ...form, probabilityOverride: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Perkiraan penutupan *" basis="22%"><input type="date" value={form.expectedClose} onChange={(e) => setForm({ ...form, expectedClose: e.target.value })} style={inputStyle} data-testid="opp-close" /></FormField>
            <FormField label="PIC sales" basis="22%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Langkah berikutnya" basis="45%"><input value={form.nextStep} onChange={(e) => setForm({ ...form, nextStep: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tanggal langkah" basis="22%"><input type="date" value={form.nextStepDate} onChange={(e) => setForm({ ...form, nextStepDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-opp">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const o = opps.find((x) => x.id === detail.id) || detail;
        return (
          <Modal title={`${o.oppNumber} — ${o.name}`} onClose={() => setDetail(null)}>
            <Grid>
              <KV label="Status"><CrmBadge status={o.status} /></KV><KV label="Tahap">{STAGE[o.stage]}</KV><KV label="Probabilitas">{o.probability}%{o.probabilityOverridden ? ' (manual)' : ''}</KV>
              <KV label="Nilai">{rupiah(o.value)}</KV><KV label="Terbobot">{rupiah((o.value || 0) * (o.probability || 0) / 100)}</KV><KV label="Perkiraan tutup">{fmtDate(o.expectedClose)}</KV>
              <KV label="Customer / prospek">{o.customerName || o.accountName}</KV><KV label="PIC">{o.ownerName}</KV><KV label="Dari lead">{o.leadNumber}</KV><KV label="Kampanye">{o.campaignName}</KV>
              <KV label="Langkah berikutnya">{o.nextStep ? `${o.nextStep}${o.nextStepDate ? ` (${fmtDate(o.nextStepDate)})` : ''}` : '-'}</KV>
              {o.status === 'won' && <KV label="Hasil">{`${rupiah(o.finalValue)}${o.newCustomerCode ? ` · customer baru ${o.newCustomerCode} (draft, lengkapi di Customer Management)` : ''}`}</KV>}
              {o.status === 'lost' && <KV label="Alasan kalah">{`${LOST_REASON[o.lostReason] || ''} ${o.lostNote || ''}`}</KV>}
            </Grid>
            {o.notes && <p style={{ fontSize: '13px' }}>{o.notes}</p>}
            {o.risk && <div style={{ border: '1px solid #ffc107', background: '#fff8e1', borderRadius: '6px', padding: '8px 12px', fontSize: '13px', margin: '8px 0' }}><b>Tinjauan Manager — risiko {o.risk}:</b> {o.reviewNote}</div>}
            <div style={{ margin: '10px 0' }}>
              {o.status === 'open' && (
                <>
                  <select value="" onChange={(e) => e.target.value && move(o, e.target.value)} style={{ ...inputStyle, width: '190px', display: 'inline-block' }} data-testid="opp-move"><option value="">Pindah tahap…</option>{STAGES.filter((k) => k !== o.stage).map((k) => <option key={k} value={k}>{STAGE[k]}</option>)}</select>
                  <button onClick={() => open(o)} style={btn('#ffc107', '#000')}>Ubah</button>
                  {mgr && <button onClick={() => setDlg({ kind: 'review', o, risk: 'medium', note: '' })} style={btn('#6f42c1')} data-testid="opp-review">Tinjau (Manager)</button>}
                  <button onClick={() => setDlg({ kind: 'win', o, customerId: o.customerId || '', quotationId: '', finalValue: o.value || 0, note: '' })} style={btn('#28a745')} data-testid="opp-win">Won</button>
                  <button onClick={() => setDlg({ kind: 'lose', o, reason: 'price', note: '' })} style={btn('#dc3545')} data-testid="opp-lose">Lost</button>
                  <button onClick={() => del(o)} style={btn('#6c757d')}>Hapus</button>
                </>
              )}
              {o.status === 'lost' && <button onClick={() => { const n = askNote('Alasan membuka kembali (wajib):'); if (n) post(o, 'reopen', { note: n }, 'Peluang dibuka kembali.'); }} style={btn('#17a2b8')}>Buka kembali</button>}
            </div>
            <HistoryTable history={o.history} />
          </Modal>
        );
      })()}

      {dlg?.kind === 'review' && (
        <Modal title={`Tinjauan ${dlg.o.oppNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Risiko" basis="30%"><select value={dlg.risk} onChange={(e) => setDlg({ ...dlg, risk: e.target.value })} style={inputStyle} data-testid="rv-risk"><option value="low">Rendah</option><option value="medium">Sedang</option><option value="high">Tinggi</option></select></FormField>
            <FormField label="Catatan tinjauan *" basis="65%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} data-testid="rv-note" /></FormField>
          </Grid>
          <button disabled={busy || !dlg.note.trim()} onClick={() => post(dlg.o, 'review', { risk: dlg.risk, note: dlg.note }, 'Tinjauan disimpan.')} style={btn('#28a745')} data-testid="confirm-review">Simpan</button>
        </Modal>
      )}
      {dlg?.kind === 'win' && (
        <Modal title={`Won — ${dlg.o.oppNumber}`} onClose={() => setDlg(null)} width={620}>
          <p style={{ fontSize: '13px' }}>Pilih customer yang sudah ada, atau biarkan kosong agar customer baru (draft) dibuat dari data prospek untuk dilengkapi di Customer Management.</p>
          <Grid>
            <FormField label="Customer" basis="48%"><select value={dlg.customerId} onChange={(e) => setDlg({ ...dlg, customerId: e.target.value, quotationId: '' })} style={inputStyle} data-testid="win-customer"><option value="">— buat customer baru —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            <FormField label="Quotation terkait" basis="48%"><select value={dlg.quotationId} onChange={(e) => setDlg({ ...dlg, quotationId: e.target.value })} style={inputStyle} data-testid="win-quotation"><option value="">— belum ada —</option>{quotations.filter((q) => dlg.customerId && q.customerId === dlg.customerId).map((q) => <option key={q.id} value={q.id}>{q.quotationNumber} ({rupiah(q.total)})</option>)}</select></FormField>
            <FormField label="Nilai akhir (Rp)" basis="30%"><input type="number" min="0" value={dlg.finalValue} onChange={(e) => setDlg({ ...dlg, finalValue: e.target.value })} style={inputStyle} data-testid="win-value" /></FormField>
            <FormField label="Catatan" basis="65%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post(dlg.o, 'win', { customerId: dlg.customerId, quotationId: dlg.quotationId, finalValue: Number(dlg.finalValue), note: dlg.note }, 'Peluang dimenangkan dan diteruskan ke proses penjualan.')} style={btn('#28a745')} data-testid="confirm-win">Tandai Won</button>
        </Modal>
      )}
      {dlg?.kind === 'lose' && (
        <Modal title={`Lost — ${dlg.o.oppNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Alasan" basis="45%"><select value={dlg.reason} onChange={(e) => setDlg({ ...dlg, reason: e.target.value })} style={inputStyle} data-testid="lose-reason">{Object.entries(LOST_REASON).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Catatan" basis="50%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post(dlg.o, 'lose', { reason: dlg.reason, note: dlg.note }, 'Peluang ditutup sebagai lost.')} style={btn('#dc3545')} data-testid="confirm-lose">Tandai Lost</button>
        </Modal>
      )}
    </div>
  );
}

function Settings({ ok, bad }) {
  const [f, setF] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { api.get('/crm/settings').then(setF).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!f) return <p>Memuat…</p>;
  const n = (k) => (e) => setF({ ...f, [k]: e.target.value === '' ? '' : Number(e.target.value) });
  const sla = (p, k) => (e) => setF({ ...f, sla: { ...f.sla, [p]: { ...f.sla[p], [k]: e.target.value === '' ? '' : Number(e.target.value) } } });
  const save = async () => { setBusy(true); try { setF(await api.put('/crm/settings', f)); ok('Pengaturan CRM disimpan.'); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  return (
    <div>
      <h4>Probabilitas tahap pipeline (%)</h4>
      <Grid>
        {[['probProspecting', 'Prospecting'], ['probQualification', 'Qualification'], ['probProposal', 'Proposal'], ['probNegotiation', 'Negotiation']].map(([k, t]) => <FormField key={k} label={t} basis="20%"><input type="number" value={f[k]} onChange={n(k)} style={inputStyle} data-testid={`set-${k}`} /></FormField>)}
        <FormField label="Peluang macet (hari tanpa pembaruan)" basis="24%"><input type="number" value={f.stalledDays} onChange={n('stalledDays')} style={inputStyle} /></FormField>
        <FormField label="Skor BANT minimum qualified" basis="24%"><input type="number" value={f.minQualifyScore} onChange={n('minQualifyScore')} style={inputStyle} /></FormField>
      </Grid>
      <h4>SLA ticket (jam)</h4>
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>Prioritas</th><th style={headCell}>Respons pertama</th><th style={headCell}>Penyelesaian</th></tr></thead>
        <tbody>{['urgent', 'high', 'normal', 'low'].map((p) => <tr key={p}><td style={cell}>{PRIORITY[p]}</td><td style={cell}><input type="number" value={f.sla[p].response} onChange={sla(p, 'response')} style={{ ...inputStyle, width: '100px' }} data-testid={`sla-${p}-resp`} /></td><td style={cell}><input type="number" value={f.sla[p].resolve} onChange={sla(p, 'resolve')} style={{ ...inputStyle, width: '100px' }} data-testid={`sla-${p}-res`} /></td></tr>)}</tbody>
      </table>
      <h4>Prioritas & tim penanggung jawab bawaan per kategori keluhan</h4>
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>Kategori</th><th style={headCell}>Prioritas bawaan</th><th style={headCell}>Tim</th></tr></thead>
        <tbody>{Object.keys(CATEGORY).map((c) => (
          <tr key={c}><td style={cell}>{CATEGORY[c]}</td>
            <td style={cell}><select value={f.categoryPriority[c]} onChange={(e) => setF({ ...f, categoryPriority: { ...f.categoryPriority, [c]: e.target.value } })} style={inputStyle}>{Object.entries(PRIORITY).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></td>
            <td style={cell}><input value={f.categoryTeam[c]} onChange={(e) => setF({ ...f, categoryTeam: { ...f.categoryTeam, [c]: e.target.value } })} style={inputStyle} /></td></tr>
        ))}</tbody>
      </table>
      <h4>Aturan retensi pelanggan</h4>
      <Grid>
        <FormField label="Tidak aktif jika tidak membeli (hari)" basis="28%"><input type="number" value={f.inactiveDays} onChange={n('inactiveDays')} style={inputStyle} data-testid="set-inactive" /></FormField>
        <FormField label="Churn jika tidak membeli (hari)" basis="28%"><input type="number" value={f.churnDays} onChange={n('churnDays')} style={inputStyle} data-testid="set-churn" /></FormField>
        <FormField label="Penurunan nilai 12 bulan berisiko (%)" basis="28%"><input type="number" value={f.revenueDropPct} onChange={n('revenueDropPct')} style={inputStyle} /></FormField>
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-crm-settings">Simpan pengaturan</button>
    </div>
  );
}
