import React, { useState, useEffect, useCallback } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole, rupiah as rp } from '../procurement/procShared';
import { Kpi, PmBadge, Rag, ProjectPicker, idx, api, btn, pctTxt, todayStr, askNote } from './pmShared';

const TYPE = { issue: 'Issue', risk: 'Risk', action: 'Tindakan' };
const STATUS_ORDER = ['open', 'mitigating', 'resolved', 'closed'];

// 9.6 Progress Monitoring
export default function ProgressModule({ role }) {
  const [tab, setTab] = useState('dash');
  const [pid, setPid] = useState('');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="progress-module">
      <h2 style={{ marginTop: 0 }}>📡 Progress Monitoring</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Bandingkan progres terverifikasi dengan baseline jadwal (SPI) dan biaya (CPI), temukan keterlambatan dan hambatan, kelola issue/risk, dan laporkan ke stakeholder.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['dash', 'Dashboard Portofolio'], ['monitor', 'Monitor Proyek'], ['issues', 'Issue & Risk Log']]} value={tab} onChange={setTab} />
      {tab === 'dash' && <Dashboard bad={bad} onOpen={(id) => { setPid(id); setTab('monitor'); }} />}
      {tab !== 'dash' && <ProjectPicker value={pid} onChange={(id) => setPid(id)} statuses={['planning', 'plan_review', 'active', 'completed']} testid="prog-project" />}
      {tab === 'monitor' && pid && <Monitor pid={pid} role={role} ok={ok} bad={bad} />}
      {tab === 'issues' && pid && <Issues pid={pid} ok={ok} bad={bad} />}
    </div>
  );
}

function Dashboard({ bad, onOpen }) {
  const [d, setD] = useState(null);
  useEffect(() => { api.get('/pm/dashboard').then(setD).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!d) return <p>Memuat…</p>;
  return (
    <div data-testid="pm-dashboard">
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
        <Kpi testid="rag-red" label="Proyek aktif — Merah" value={d.rag.red} tone={d.rag.red ? '#fff4f4' : undefined} />
        <Kpi testid="rag-amber" label="Kuning" value={d.rag.amber} />
        <Kpi testid="rag-green" label="Hijau" value={d.rag.green} />
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>RAG</th><th style={headCell}>Proyek</th><th style={headCell}>PM</th><th style={headCell}>Progres / rencana</th><th style={headCell}>SPI</th><th style={headCell}>CPI</th><th style={headCell}>Task terlambat</th><th style={headCell}>Milestone</th><th style={headCell}>Issue terbuka</th><th style={headCell}>Prakiraan selesai</th><th style={headCell} /></tr></thead>
          <tbody>
            {d.projects.map((p) => (
              <tr key={p.id} data-testid={`dash-row-${p.name}`}>
                <td style={cell}><Rag value={p.rag} /></td><td style={cell}><b>{p.projectNumber}</b> {p.name}<div style={{ fontSize: '11px' }}><PmBadge status={p.status} /></div></td><td style={cell}>{p.pmName || '-'}</td>
                <td style={cell}>{pctTxt(p.progress)} / {pctTxt(p.planned)}</td><td style={cell}>{idx(p.spi)} <Rag value={p.scheduleRag} /></td><td style={cell}>{idx(p.cpi)} <Rag value={p.costRag} /></td>
                <td style={{ ...cell, color: p.delayedCount ? '#a71d2a' : undefined }}>{p.delayedCount}</td><td style={cell}>{p.milestonesAchieved}/{p.milestonesTotal}</td><td style={cell}>{p.openIssues}{p.highIssues ? <span style={{ color: '#a71d2a' }}> ({p.highIssues} tinggi)</span> : null}</td>
                <td style={cell}>{p.forecastEnd ? fmtDate(p.forecastEnd) : '-'}{p.slipDays > 0 ? <div style={{ color: '#a71d2a', fontSize: '11px' }}>+{p.slipDays} hari dari {fmtDate(p.endDate)}</div> : null}</td>
                <td style={cell}><button onClick={() => onOpen(p.id)} style={btn('#17a2b8')} data-testid={`dash-open-${p.name}`}>Monitor</button></td>
              </tr>
            ))}
            {d.projects.length === 0 && <tr><td style={cell} colSpan={11}>Belum ada proyek dalam perencanaan/aktif.</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function Monitor({ pid, role, ok, bad }) {
  const [m, setM] = useState(null);
  const [rep, setRep] = useState(null);
  const [busy, setBusy] = useState(false);
  const load = useCallback(async () => { try { setM(await api.get(`/pm/projects/${pid}/monitor`)); } catch (e) { bad(e.message); } }, [pid]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { load(); }, [load]);
  if (!m) return <p>Memuat…</p>;
  const scan = async () => { setBusy(true); try { const r = await api.post(`/pm/projects/${pid}/issues/scan`, {}); ok(r.created ? `${r.created} issue baru dicatat dari pemindaian.` : 'Tidak ada issue baru.'); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const sendReport = async () => {
    setBusy(true);
    try { await api.post(`/pm/projects/${pid}/reports`, rep); setRep(null); ok('Laporan status dikirim ke stakeholder.'); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const tc = m.taskCounts;
  return (
    <div data-testid="monitor-view">
      <h3 style={{ margin: '4px 0' }}>{m.project.projectNumber} — {m.project.name} <PmBadge status={m.project.status} /> <Rag value={m.rag} /></h3>
      {!m.hasBaseline && <div style={{ background: '#fff3cd', color: '#856404', padding: '6px 10px', borderRadius: '4px', fontSize: '13px' }}>Baseline belum ditetapkan — rencana kemajuan memakai jadwal saat ini.</div>}
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '10px 0' }}>
        <Kpi testid="mn-progress" label="Progres terverifikasi" value={pctTxt(m.progress)} sub={`rencana ${pctTxt(m.planned)}`} />
        <Kpi testid="mn-spi" label="SPI (jadwal)" value={<span>{idx(m.spi)} <Rag value={m.scheduleRag} /></span>} sub={m.slipDays > 0 ? `prakiraan selesai +${m.slipDays} hari` : 'sesuai jadwal'} />
        <Kpi testid="mn-cpi" label="CPI (biaya)" value={<span>{idx(m.cpi)} <Rag value={m.costRag} /></span>} sub={`aktual ${rp(m.actual)} · EAC ${rp(m.eac)}`} />
        <Kpi testid="mn-late" label="Task terlambat" value={m.delayedCount} tone={m.delayedCount ? '#fff4f4' : undefined} sub={`${tc.blocked} terhambat · ${m.awaitingVerification} menunggu verifikasi`} />
        <Kpi testid="mn-ms" label="Milestone" value={`${m.milestonesAchieved}/${m.milestonesTotal}`} />
        <Kpi testid="mn-issues" label="Issue/risk terbuka" value={m.openIssues} sub={`${m.highIssues} tinggi/kritis`} />
      </div>
      <p style={{ fontSize: '13px' }}>Status task: {tc.todo} to do · {tc.in_progress} berjalan · {tc.blocked} terhambat · {tc.review} menunggu verifikasi · {tc.done} selesai (dari {m.taskTotal}).</p>
      <div style={{ margin: '8px 0' }}>
        {m.project.status === 'active' && <button disabled={busy} onClick={scan} style={btn('#fd7e14')} data-testid="scan-issues">Pindai keterlambatan & hambatan → issue log</button>}
        <button onClick={() => setRep({ summary: '', accomplishments: '', nextSteps: '', decisions: '' })} style={btn('#6f42c1')} data-testid="new-report">Buat laporan status</button>
        <button onClick={load} style={btn('#17a2b8')}>Muat ulang</button>
      </div>
      <h4>Keterlambatan</h4>
      <table style={tableStyle} data-testid="delayed-table">
        <thead><tr><th style={headCell}>Task</th><th style={headCell}>PIC</th><th style={headCell}>Tenggat</th><th style={headCell}>Terlambat</th><th style={headCell}>Progres verifikasi</th><th style={headCell}>Status / hambatan</th></tr></thead>
        <tbody>{m.delayed.map((t) => <tr key={t.id}><td style={cell}>{t.wbsCode} {t.name}</td><td style={cell}>{t.picName}</td><td style={cell}>{fmtDate(t.endDate)}</td><td style={{ ...cell, color: '#a71d2a' }}>{t.daysLate} hari</td><td style={cell}>{pctTxt(t.verifiedPct)}</td><td style={cell}><PmBadge status={t.status} />{t.blocker ? ` ${t.blocker}` : ''}</td></tr>)}{m.delayed.length === 0 && <tr><td style={cell} colSpan={6}>Tidak ada task terlambat.</td></tr>}</tbody>
      </table>
      <h4>Milestone mendekati/melewati tenggat</h4>
      <table style={tableStyle}>
        <tbody>{m.upcomingMilestones.map((x) => <tr key={x.id}><td style={cell}>◆ {x.name}</td><td style={cell}>{fmtDate(x.dueDate)}</td><td style={{ ...cell, color: x.overdue ? '#a71d2a' : '#856404' }}>{x.overdue ? 'Terlambat' : 'Mendekati tenggat'}</td></tr>)}{m.upcomingMilestones.length === 0 && <tr><td style={cell}>Tidak ada.</td></tr>}</tbody>
      </table>
      <h4>Laporan status terakhir</h4>
      {(m.reports || []).length === 0 ? <p style={{ color: '#777' }}>Belum ada laporan.</p> : m.reports.map((r) => (
        <div key={r.id} style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px 12px', margin: '6px 0', fontSize: '13px' }} data-testid="status-report">
          <b>{fmtDate(r.reportDate)}</b> — {r.createdByName} · <Rag value={r.snapshot?.rag} /> progres {pctTxt(r.snapshot?.progress)} · SPI {idx(r.snapshot?.spi)} · CPI {idx(r.snapshot?.cpi)}
          <div>{r.summary}</div>{r.accomplishments && <div><b>Capaian:</b> {r.accomplishments}</div>}{r.nextSteps && <div><b>Langkah berikut:</b> {r.nextSteps}</div>}{r.decisions && <div><b>Keputusan diperlukan:</b> {r.decisions}</div>}
        </div>
      ))}
      {rep && (
        <Modal title="Laporan status ke stakeholder" onClose={() => setRep(null)} width={700}>
          <p style={{ fontSize: '12px', color: '#666' }}>Metrik progres, SPI, CPI, dan issue diambil otomatis saat laporan dikirim.</p>
          <FormField label="Ringkasan *" basis="100%"><textarea value={rep.summary} onChange={(e) => setRep({ ...rep, summary: e.target.value })} style={{ ...inputStyle, minHeight: '64px' }} data-testid="rp-summary" /></FormField>
          <FormField label="Capaian periode ini" basis="100%"><input value={rep.accomplishments} onChange={(e) => setRep({ ...rep, accomplishments: e.target.value })} style={inputStyle} /></FormField>
          <FormField label="Langkah berikutnya / tindakan korektif" basis="100%"><input value={rep.nextSteps} onChange={(e) => setRep({ ...rep, nextSteps: e.target.value })} style={inputStyle} /></FormField>
          <FormField label="Keputusan yang diperlukan" basis="100%"><input value={rep.decisions} onChange={(e) => setRep({ ...rep, decisions: e.target.value })} style={inputStyle} /></FormField>
          <button disabled={busy || !rep.summary.trim()} onClick={sendReport} style={btn('#28a745')} data-testid="send-report">Kirim laporan</button>
        </Modal>
      )}
    </div>
  );
}

function Issues({ pid, ok, bad }) {
  const { data: list, reload } = useData(`/pm/issues?projectId=${pid}`);
  const { data: tasks } = useData(`/pm/tasks?projectId=${pid}`);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [busy, setBusy] = useState(false);
  const cur = detail && list.find((i) => i.id === detail);
  const blank = () => ({ type: 'issue', title: '', description: '', severity: 'medium', probability: 3, impact: 3, ownerName: '', dueDate: '', response: '', taskId: '' });
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: pid, probability: Number(form.probability), impact: Number(form.impact) };
    try { if (form.id) await api.put(`/pm/issues/${form.id}`, body); else await api.post('/pm/issues', body); setForm(null); ok('Tersimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const setStatus = async (i, status) => {
    let note = '';
    if (['resolved', 'closed'].includes(status)) { note = askNote('Hasil / penyelesaian (wajib):'); if (!note) return; }
    try { await api.post(`/pm/issues/${i.id}/status`, { status, note }); ok('Status diperbarui.'); await reload(); } catch (e) { bad(e.message); }
  };
  const del = async (i) => { if (!window.confirm('Hapus?')) return; try { await api.del(`/pm/issues/${i.id}`); ok('Dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="issues-tab">
      <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-issue">+ Issue / risk / tindakan</button>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Jenis</th><th style={headCell}>Judul</th><th style={headCell}>Tingkat</th><th style={headCell}>PIC</th><th style={headCell}>Tenggat</th><th style={headCell}>Sumber</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((i) => (
            <tr key={i.id} data-testid={`issue-row-${i.title}`} style={{ background: i.overdue ? '#fff4f4' : undefined }}>
              <td style={cell}>{TYPE[i.type]}</td><td style={cell}><b>{i.title}</b>{i.type === 'risk' ? <div style={{ fontSize: '11px', color: '#777' }}>skor {i.score} (P{i.probability}×I{i.impact})</div> : null}</td><td style={cell}><PmBadge status={i.severity} /></td>
              <td style={cell}>{i.ownerName}</td><td style={cell}>{i.dueDate ? fmtDate(i.dueDate) : '-'}{i.overdue ? <div style={{ fontSize: '11px', color: '#a71d2a' }}>terlambat</div> : null}</td><td style={cell}>{{ manual: 'Manual', schedule: 'Jadwal (otomatis)', cost: 'Biaya (otomatis)' }[i.source] || i.source}</td><td style={cell}><PmBadge status={i.status} /></td>
              <td style={cell}><button onClick={() => setDetail(i.id)} style={btn('#17a2b8')} data-testid={`issue-open-${i.title}`}>Buka</button></td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada issue/risk.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? 'Ubah' : 'Issue / risk / tindakan baru'} onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Jenis" basis="16%"><select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} style={inputStyle} data-testid="is-type">{Object.entries(TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Judul *" basis="60%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="is-title" /></FormField>
            {form.type === 'risk' ? (<>
              <FormField label="Probabilitas (1-5)" basis="16%"><input type="number" min="1" max="5" value={form.probability} onChange={(e) => setForm({ ...form, probability: e.target.value })} style={inputStyle} data-testid="is-prob" /></FormField>
              <FormField label="Dampak (1-5)" basis="16%"><input type="number" min="1" max="5" value={form.impact} onChange={(e) => setForm({ ...form, impact: e.target.value })} style={inputStyle} data-testid="is-impact" /></FormField>
            </>) : <FormField label="Keparahan" basis="20%"><select value={form.severity} onChange={(e) => setForm({ ...form, severity: e.target.value })} style={inputStyle} data-testid="is-sev"><option value="low">Rendah</option><option value="medium">Sedang</option><option value="high">Tinggi</option><option value="critical">Kritis</option></select></FormField>}
            <FormField label="PIC" basis="22%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tenggat" basis="18%"><input type="date" value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Task terkait" basis="32%"><select value={form.taskId} onChange={(e) => setForm({ ...form, taskId: e.target.value })} style={inputStyle}><option value="">—</option>{tasks.map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></FormField>
            <FormField label="Uraian" basis="100%"><textarea value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
            <FormField label="Rencana tindakan / mitigasi" basis="100%"><input value={form.response} onChange={(e) => setForm({ ...form, response: e.target.value })} style={inputStyle} data-testid="is-response" /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-issue">Simpan</button>
        </Modal>
      )}
      {cur && (
        <Modal title={`${TYPE[cur.type]} — ${cur.title}`} onClose={() => setDetail(null)} width={720}>
          <Grid>
            <KV label="Status"><PmBadge status={cur.status} /></KV><KV label="Tingkat"><PmBadge status={cur.severity} /></KV><KV label="PIC">{cur.ownerName}</KV><KV label="Tenggat">{cur.dueDate ? fmtDate(cur.dueDate) : '-'}</KV><KV label="Task">{cur.taskName || '-'}</KV>
          </Grid>
          {cur.description && <p style={{ fontSize: '13px' }}>{cur.description}</p>}
          {cur.response && <p style={{ fontSize: '13px' }}><b>Tindakan:</b> {cur.response}</p>}
          {cur.resolution && <p style={{ fontSize: '13px' }}><b>Hasil:</b> {cur.resolution}</p>}
          <div style={{ margin: '10px 0' }}>
            {['open', 'mitigating'].includes(cur.status) && <button onClick={() => { setForm({ ...cur }); setDetail(null); }} style={btn('#ffc107', '#000')}>Ubah</button>}
            {STATUS_ORDER.filter((s) => s !== cur.status && cur.status !== 'closed').map((s) => <button key={s} onClick={() => setStatus(cur, s)} style={btn(s === 'resolved' ? '#28a745' : s === 'closed' ? '#6c757d' : '#17a2b8')} data-testid={`issue-to-${s}`}>→ {{ open: 'Terbuka', mitigating: 'Ditangani', resolved: 'Teratasi', closed: 'Tutup' }[s]}</button>)}
            {cur.status === 'open' && cur.source === 'manual' && <button onClick={() => del(cur)} style={btn('#dc3545')}>Hapus</button>}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}
    </div>
  );
}
