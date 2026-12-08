import React, { useState, useEffect } from 'react';
import { TabBar } from '../../components/hrShared';
import { Notice, cell, headCell, tableStyle, rupiah as rp } from '../procurement/procShared';
import { Kpi, PmBadge, Rag, ProjectPicker, REV_METHOD, api, btn, pctTxt } from './pmShared';

// 9.7 Project Profitability Reporting
export default function ProfitModule() {
  const [tab, setTab] = useState('portfolio');
  const [pid, setPid] = useState('');
  const [msg, setMsg] = useState(null);
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="profit-module">
      <h2 style={{ marginTop: 0 }}>📊 Project Profitability</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Laba rugi proyek: pendapatan diakui menurut metode proyek (persentase penyelesaian, milestone, atau invoice), biaya aktual per kelompok, margin berjalan, dan proyeksi profit akhir terhadap target margin.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['portfolio', 'Portofolio'], ['project', 'P&L Proyek']]} value={tab} onChange={setTab} />
      {tab === 'portfolio' && <Portfolio bad={bad} onOpen={(id) => { setPid(id); setTab('project'); }} />}
      {tab === 'project' && (<><ProjectPicker value={pid} onChange={(id) => setPid(id)} statuses={['planning', 'plan_review', 'active', 'completed']} testid="profit-project" />{pid && <ProjectPnl pid={pid} bad={bad} />}</>)}
    </div>
  );
}

const stat = (s) => <span><Rag value={s} /> {{ green: 'sesuai target', amber: 'di bawah target', red: 'jauh di bawah target / rugi' }[s]}</span>;

function Portfolio({ bad, onOpen }) {
  const [d, setD] = useState(null);
  useEffect(() => { api.get('/pm/profitability').then(setD).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!d) return <p>Memuat…</p>;
  const t = d.totals;
  return (
    <div data-testid="profit-portfolio">
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
        <Kpi testid="pf-rev" label="Pendapatan diakui" value={rp(t.recognizedRevenue)} /><Kpi testid="pf-cost" label="Biaya aktual" value={rp(t.actualCost)} /><Kpi testid="pf-margin" label="Margin berjalan" value={rp(t.marginToDate)} />
        <Kpi testid="pf-fprofit" label="Proyeksi profit akhir" value={rp(t.forecastProfit)} sub={`margin ${pctTxt(t.forecastMarginPct)}`} />
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Proyek</th><th style={headCell}>Kontrak</th><th style={headCell}>Diakui</th><th style={headCell}>Biaya aktual</th><th style={headCell}>Margin berjalan</th><th style={headCell}>Proyeksi biaya</th><th style={headCell}>Proyeksi profit</th><th style={headCell}>Margin proyeksi / target</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
          <tbody>
            {d.projects.map((p) => (
              <tr key={p.projectId} data-testid={`pfrow-${p.name}`}>
                <td style={cell}><b>{p.projectNumber}</b> {p.name}<div style={{ fontSize: '11px' }}><PmBadge status={p.status} /></div></td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.contractValue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.recognizedRevenue)}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rp(p.actualCost)}</td><td style={{ ...cell, textAlign: 'right', color: p.marginToDate < 0 ? '#a71d2a' : undefined }}>{rp(p.marginToDate)} ({pctTxt(p.marginPctToDate)})</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rp(p.forecastCost)}</td><td style={{ ...cell, textAlign: 'right', color: p.forecastProfit < 0 ? '#a71d2a' : '#155724' }}>{rp(p.forecastProfit)}</td><td style={cell}>{pctTxt(p.forecastMarginPct)} / {pctTxt(p.targetMarginPct)}</td><td style={cell}><Rag value={p.profitStatus} /></td>
                <td style={cell}><button onClick={() => onOpen(p.projectId)} style={btn('#17a2b8')} data-testid={`pf-open-${p.name}`}>P&L</button></td>
              </tr>
            ))}
            {d.projects.length === 0 && <tr><td style={cell} colSpan={10}>Belum ada proyek aktif/selesai.</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function ProjectPnl({ pid, bad }) {
  const [p, setP] = useState(null);
  useEffect(() => { setP(null); api.get(`/pm/projects/${pid}/profitability`).then(setP).catch((e) => bad(e.message)); }, [pid]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!p) return <p>Memuat…</p>;
  const m = p.revenueMeasures;
  return (
    <div data-testid="project-pnl">
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '10px 0' }}>
        <Kpi testid="pl-contract" label="Nilai kontrak" value={rp(p.contractValue)} sub={`metode: ${REV_METHOD[p.revenueMethod]}`} />
        <Kpi testid="pl-rev" label="Pendapatan diakui" value={rp(p.recognizedRevenue)} sub={`progres ${pctTxt(p.progress)}`} />
        <Kpi testid="pl-cost" label="Biaya aktual" value={rp(p.actualCost)} sub={`komitmen ${rp(p.committedCost)}`} />
        <Kpi testid="pl-margin" label="Margin berjalan" value={rp(p.marginToDate)} sub={pctTxt(p.marginPctToDate)} tone={p.marginToDate < 0 ? '#fff4f4' : undefined} />
      </div>
      <h4>Laba rugi proyek (sampai saat ini)</h4>
      <table style={tableStyle} data-testid="pnl-table">
        <tbody>
          {p.pnl.map((x, i) => <tr key={i}><td style={cell}>{x.label}</td><td style={{ ...cell, textAlign: 'right', color: x.amount < 0 ? '#a71d2a' : undefined }}>{rp(x.amount)}</td></tr>)}
          <tr style={{ fontWeight: 700, background: '#f6f7f9' }}><td style={cell}>Margin proyek</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.marginToDate)} ({pctTxt(p.marginPctToDate)})</td></tr>
        </tbody>
      </table>
      <h4>Perbandingan ukuran pendapatan</h4>
      <table style={tableStyle}>
        <tbody>
          <tr><td style={cell}>Persentase penyelesaian × kontrak</td><td style={{ ...cell, textAlign: 'right' }}>{rp(m.percentComplete)}</td></tr>
          <tr><td style={cell}>Milestone tercapai (penagihan)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(m.milestone)}</td></tr>
          <tr><td style={cell}>Invoice ditagihkan (setelah credit note)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(m.invoiced)}</td></tr>
        </tbody>
      </table>
      <h4>Proyeksi akhir proyek</h4>
      <table style={tableStyle} data-testid="forecast-table">
        <tbody>
          <tr><td style={cell}>Pendapatan akhir (kontrak + perubahan)</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.forecastRevenue)}</td></tr>
          <tr><td style={cell}>Biaya anggaran</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.budgetCost)}</td></tr>
          <tr><td style={cell}>Proyeksi biaya akhir (EAC{p.cpi ? `, CPI ${p.cpi}` : ''})</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.forecastCost)}</td></tr>
          <tr style={{ fontWeight: 700 }}><td style={cell}>Proyeksi profit akhir</td><td style={{ ...cell, textAlign: 'right', color: p.forecastProfit < 0 ? '#a71d2a' : '#155724' }}>{rp(p.forecastProfit)}</td></tr>
          <tr><td style={cell}>Margin: rencana {pctTxt(p.plannedMarginPct)} · proyeksi {pctTxt(p.forecastMarginPct)} · target {pctTxt(p.targetMarginPct)}</td><td style={{ ...cell, textAlign: 'right' }}>{stat(p.profitStatus)}</td></tr>
        </tbody>
      </table>
      {p.forecastProfit < 0 && <div style={{ background: '#f8d7da', color: '#721c24', padding: '8px 12px', borderRadius: '4px', marginTop: '8px' }} data-testid="loss-alert">Proyek diproyeksikan merugi {rp(-p.forecastProfit)} — tinjau biaya dan pendapatan (change request / tindakan korektif).</div>}
    </div>
  );
}
