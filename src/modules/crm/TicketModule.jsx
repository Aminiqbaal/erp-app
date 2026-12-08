import React, { useState } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtTime, fmtDate } from '../procurement/procShared';
import { FilterBar, matches } from '../sales/salesShared';
import { Kpi, CrmBadge, CATEGORY, PRIORITY, ROOT_CAUSE, CHANNEL, api, btn, pctTxt, askNote, todayStr, addDaysStr } from './crmShared';

const STATUS = [['open', 'Terbuka'], ['investigating', 'Diinvestigasi'], ['escalated', 'Eskalasi'], ['solution_provided', 'Solusi disampaikan'], ['resolved', 'Terselesaikan'], ['closed', 'Ditutup']];
const blank = () => ({ customerId: '', contactName: '', contactPhone: '', channel: 'phone', category: 'service', priority: '', subject: '', description: '', soId: '', invoiceId: '' });
const hrs = (v) => (v === undefined ? '-' : `${Math.abs(v) < 1 ? Math.round(Math.abs(v) * 60) + ' mnt' : Math.abs(v).toFixed(1) + ' jam'}`);

// 8.4 Customer Service & Complaint Handling
export default function TicketModule() {
  const [tab, setTab] = useState('tickets');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="ticket-module">
      <h2 style={{ marginTop: 0 }}>🎧 Customer Service & Complaint Handling</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Ticket keluhan dengan prioritas, tim, dan target SLA otomatis; investigasi, eskalasi ke supervisor, solusi, konfirmasi pelanggan, dan analisis akar masalah.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['tickets', 'Ticket'], ['report', 'Laporan SLA & Akar Masalah']]} value={tab} onChange={setTab} />
      {tab === 'tickets' ? <Tickets ok={ok} bad={bad} /> : <Report bad={bad} />}
    </div>
  );
}

function Tickets({ ok, bad }) {
  const { data: list, reload, loading } = useData('/crm/tickets');
  const { data: customers } = useData('/customers');
  const { data: sos } = useData('/sales-orders');
  const { data: invoices } = useData('/finance/ar/invoices');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [dlg, setDlg] = useState(null);
  const [busy, setBusy] = useState(false);
  const rows = list.filter((t) => (!st || t.status === st) && matches(t, q, ['ticketNumber', 'customerName', 'subject', 'assignee']));
  const cur = detail && (list.find((t) => t.id === detail.id) || detail);

  const save = async () => {
    setBusy(true);
    try { if (form.id) await api.put(`/crm/tickets/${form.id}`, form); else await api.post('/crm/tickets', form); setForm(null); ok('Ticket disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const post = async (t, path, body, text) => { setBusy(true); try { await api.post(`/crm/tickets/${t.id}/${path}`, body || {}); ok(text); setDlg(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async (t) => { if (!window.confirm(`Hapus ${t.ticketNumber}?`)) return; try { await api.del(`/crm/tickets/${t.id}`); ok('Ticket dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  const open = (t) => setForm(t ? { ...blank(), ...t, priority: t.priorityAuto ? '' : t.priority } : blank());
  const live = (t) => ['open', 'investigating', 'escalated', 'solution_provided'].includes(t.status);

  const Sla = ({ t }) => (
    <span title={`Batas selesai: ${fmtTime(t.resolveDueAt)}`}>
      <CrmBadge status={t.slaState} />{live(t) ? <div style={{ fontSize: '11px', color: t.remainingHours < 0 ? '#a71d2a' : '#777' }}>{t.remainingHours < 0 ? `lewat ${hrs(t.remainingHours)}` : `sisa ${hrs(t.remainingHours)}`}</div> : null}
    </span>
  );

  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-ticket">+ Ticket baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. ticket / customer / subjek / PIC…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. ticket</th><th style={headCell}>Customer</th><th style={headCell}>Subjek</th><th style={headCell}>Kategori / tim</th><th style={headCell}>Prioritas</th><th style={headCell}>PIC</th><th style={headCell}>SLA</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
            <tbody>
              {rows.map((t) => (
                <tr key={t.id} data-testid={`tk-row-${t.ticketNumber}`} style={{ background: t.needsEscalation ? '#fff4f4' : undefined }}>
                  <td style={cell}><b>{t.ticketNumber}</b></td><td style={cell}>{t.customerName}</td><td style={cell}>{t.subject}</td>
                  <td style={cell}>{CATEGORY[t.category]}<div style={{ fontSize: '11px', color: '#777' }}>{t.team}</div></td><td style={cell}><CrmBadge status={t.priority} /></td><td style={cell}>{t.assignee || '-'}</td>
                  <td style={cell}><Sla t={t} /></td><td style={cell}><CrmBadge status={t.status} />{t.needsEscalation ? <div style={{ fontSize: '11px', color: '#a71d2a' }}>perlu eskalasi</div> : null}</td>
                  <td style={cell}><button onClick={() => setDetail(t)} style={btn('#17a2b8')} data-testid={`tk-open-${t.ticketNumber}`}>Buka</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada ticket.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? `Ubah ${form.ticketNumber}` : 'Ticket keluhan baru'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Customer *" basis="40%"><select value={form.customerId} onChange={(e) => setForm({ ...form, customerId: e.target.value, soId: '', invoiceId: '' })} style={inputStyle} data-testid="tk-customer"><option value="">— pilih —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            <FormField label="Kontak pelapor" basis="22%"><input value={form.contactName} onChange={(e) => setForm({ ...form, contactName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Telepon" basis="18%"><input value={form.contactPhone} onChange={(e) => setForm({ ...form, contactPhone: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kanal" basis="16%"><select value={form.channel} onChange={(e) => setForm({ ...form, channel: e.target.value })} style={inputStyle}>{['phone', 'email', 'whatsapp', 'web', 'visit', 'other'].map((k) => <option key={k} value={k}>{CHANNEL[k] || k}</option>)}</select></FormField>
            <FormField label="Kategori *" basis="22%"><select value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} data-testid="tk-category">{Object.entries(CATEGORY).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Prioritas" basis="22%"><select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })} style={inputStyle} data-testid="tk-priority"><option value="">Otomatis (dari kategori)</option>{Object.entries(PRIORITY).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Sales Order terkait" basis="28%"><select value={form.soId} onChange={(e) => setForm({ ...form, soId: e.target.value })} style={inputStyle}><option value="">—</option>{sos.filter((s) => s.customerId === form.customerId).map((s) => <option key={s.id} value={s.id}>{s.soNumber}</option>)}</select></FormField>
            <FormField label="Invoice terkait" basis="28%"><select value={form.invoiceId} onChange={(e) => setForm({ ...form, invoiceId: e.target.value })} style={inputStyle}><option value="">—</option>{invoices.filter((i) => i.customerId === form.customerId).map((i) => <option key={i.id} value={i.id}>{i.invoiceNumber}</option>)}</select></FormField>
            <FormField label="Subjek *" basis="100%"><input value={form.subject} onChange={(e) => setForm({ ...form, subject: e.target.value })} style={inputStyle} data-testid="tk-subject" /></FormField>
            <FormField label="Uraian keluhan *" basis="100%"><textarea value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={{ ...inputStyle, minHeight: '70px' }} data-testid="tk-desc" /></FormField>
          </Grid>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-ticket">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {cur && (
        <Modal title={`${cur.ticketNumber} — ${cur.subject}`} onClose={() => setDetail(null)}>
          <Grid>
            <KV label="Status"><CrmBadge status={cur.status} /></KV><KV label="Prioritas"><CrmBadge status={cur.priority} />{cur.priorityAuto ? ' (otomatis)' : ''}</KV><KV label="SLA"><Sla t={cur} /></KV>
            <KV label="Customer">{cur.customerName}</KV><KV label="Pelapor">{[cur.contactName, cur.contactPhone].filter(Boolean).join(' · ')}</KV><KV label="Kanal">{CHANNEL[cur.channel]}</KV>
            <KV label="Kategori / tim">{CATEGORY[cur.category]} / {cur.team}</KV><KV label="PIC">{cur.assignee || '-'}</KV><KV label="Eskalasi">{cur.escalatedTo ? `${cur.escalatedTo}: ${cur.escalationReason}` : '-'}</KV>
            <KV label="Respons pertama dibatasi">{fmtTime(cur.responseDueAt)}</KV><KV label="Penyelesaian dibatasi">{fmtTime(cur.resolveDueAt)}</KV><KV label="Dokumen terkait">{[cur.soNumber, cur.invoiceNumber].filter(Boolean).join(' · ') || '-'}</KV>
          </Grid>
          <p style={{ fontSize: '13px' }}>{cur.description}</p>
          {cur.solution && <div style={{ border: '1px solid #ffc107', background: '#fff8e1', borderRadius: '6px', padding: '8px 12px', fontSize: '13px', margin: '8px 0' }}><b>Solusi:</b> {cur.solution}</div>}
          {cur.status === 'closed' && <div style={{ border: '1px solid #28a745', background: '#f1fbf3', borderRadius: '6px', padding: '8px 12px', fontSize: '13px', margin: '8px 0' }}><b>Akar masalah — {ROOT_CAUSE[cur.rootCauseCategory]}:</b> {cur.rootCause}{cur.preventiveAction ? ` · Pencegahan: ${cur.preventiveAction}` : ''}</div>}
          {(cur.notes || []).length > 0 && <div style={{ margin: '8px 0' }}><b>Catatan penanganan</b>{cur.notes.map((n, i) => <div key={i} style={{ fontSize: '12px', borderBottom: '1px solid #eee', padding: '3px 0' }}>{fmtTime(n.at)} — {n.by}{n.internal ? ' 🔒 internal' : ''}: {n.text}</div>)}</div>}
          <div style={{ margin: '10px 0' }}>
            {['open', 'investigating'].includes(cur.status) && <button onClick={() => open(cur)} style={btn('#ffc107', '#000')}>Ubah</button>}
            {['open', 'investigating', 'escalated'].includes(cur.status) && <button onClick={() => setDlg({ kind: 'assign', t: cur, assignee: cur.assignee || '', team: cur.team || '', note: '' })} style={btn('#17a2b8')} data-testid="tk-assign">Tugaskan / investigasi</button>}
            {live(cur) && <button onClick={() => setDlg({ kind: 'note', t: cur, note: '', internal: true })} style={btn('#6f42c1')} data-testid="tk-note">Tambah catatan</button>}
            {['open', 'investigating'].includes(cur.status) && <button onClick={() => setDlg({ kind: 'escalate', t: cur, reason: '', supervisor: '' })} style={btn('#fd7e14')} data-testid="tk-escalate">Eskalasi ke supervisor</button>}
            {['open', 'investigating', 'escalated'].includes(cur.status) && <button onClick={() => setDlg({ kind: 'solution', t: cur, solution: '' })} style={btn('#28a745')} data-testid="tk-solution">Sampaikan solusi</button>}
            {cur.status === 'solution_provided' && <button onClick={() => setDlg({ kind: 'confirm', t: cur, by: 'customer', note: '', satisfaction: 0 })} style={btn('#28a745')} data-testid="tk-confirm">Konfirmasi selesai</button>}
            {['solution_provided', 'resolved', 'closed'].includes(cur.status) && <button onClick={() => { const n = askNote('Alasan membuka kembali (wajib):'); if (n) post(cur, 'reopen', { note: n }, 'Ticket dibuka kembali.'); }} style={btn('#dc3545')}>Buka kembali</button>}
            {cur.status === 'resolved' && <button onClick={() => setDlg({ kind: 'close', t: cur, rootCauseCategory: 'other', rootCause: '', preventiveAction: '' })} style={btn('#6c757d')} data-testid="tk-close">Tutup & akar masalah</button>}
            {cur.status === 'open' && !cur.assignee && (cur.notes || []).length === 0 && <button onClick={() => del(cur)} style={btn('#dc3545')}>Hapus</button>}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}

      {dlg?.kind === 'assign' && (
        <Modal title={`Tugaskan ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Penanggung jawab *" basis="45%"><input value={dlg.assignee} onChange={(e) => setDlg({ ...dlg, assignee: e.target.value })} style={inputStyle} data-testid="as-assignee" /></FormField>
            <FormField label="Tim" basis="45%"><input value={dlg.team} onChange={(e) => setDlg({ ...dlg, team: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !dlg.assignee.trim()} onClick={() => post(dlg.t, 'assign', { assignee: dlg.assignee, team: dlg.team, note: dlg.note }, 'Ticket ditugaskan.')} style={btn('#28a745')} data-testid="confirm-assign">Simpan</button>
        </Modal>
      )}
      {dlg?.kind === 'note' && (
        <Modal title={`Catatan ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={560}>
          <FormField label="Catatan investigasi / komunikasi *" basis="100%"><textarea value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={{ ...inputStyle, minHeight: '70px' }} data-testid="nt-text" /></FormField>
          <label style={{ display: 'block', margin: '6px 0' }}><input type="checkbox" checked={dlg.internal} onChange={(e) => setDlg({ ...dlg, internal: e.target.checked })} /> Catatan internal (tidak dihitung sebagai respons ke pelanggan)</label>
          <button disabled={busy || !dlg.note.trim()} onClick={() => post(dlg.t, 'note', { note: dlg.note, internal: dlg.internal }, 'Catatan ditambahkan.')} style={btn('#28a745')} data-testid="confirm-note">Simpan</button>
        </Modal>
      )}
      {dlg?.kind === 'escalate' && (
        <Modal title={`Eskalasi ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Supervisor" basis="40%"><input value={dlg.supervisor} placeholder="Supervisor" onChange={(e) => setDlg({ ...dlg, supervisor: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Alasan eskalasi *" basis="55%"><input value={dlg.reason} onChange={(e) => setDlg({ ...dlg, reason: e.target.value })} style={inputStyle} data-testid="es-reason" /></FormField>
          </Grid>
          <button disabled={busy || !dlg.reason.trim()} onClick={() => post(dlg.t, 'escalate', { reason: dlg.reason, supervisor: dlg.supervisor }, 'Ticket dieskalasi.')} style={btn('#fd7e14')} data-testid="confirm-escalate">Eskalasi</button>
        </Modal>
      )}
      {dlg?.kind === 'solution' && (
        <Modal title={`Solusi ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={560}>
          <FormField label="Solusi yang disampaikan ke pelanggan *" basis="100%"><textarea value={dlg.solution} onChange={(e) => setDlg({ ...dlg, solution: e.target.value })} style={{ ...inputStyle, minHeight: '80px' }} data-testid="sol-text" /></FormField>
          <button disabled={busy || !dlg.solution.trim()} onClick={() => post(dlg.t, 'solution', { solution: dlg.solution }, 'Solusi dicatat.')} style={btn('#28a745')} data-testid="confirm-solution">Simpan</button>
        </Modal>
      )}
      {dlg?.kind === 'confirm' && (
        <Modal title={`Konfirmasi ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Dikonfirmasi oleh" basis="40%"><select value={dlg.by} onChange={(e) => setDlg({ ...dlg, by: e.target.value })} style={inputStyle}><option value="customer">Pelanggan</option><option value="staff">Petugas</option></select></FormField>
            <FormField label="Kepuasan (0-5)" basis="25%"><input type="number" min="0" max="5" value={dlg.satisfaction} onChange={(e) => setDlg({ ...dlg, satisfaction: Number(e.target.value) })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post(dlg.t, 'confirm', { by: dlg.by, note: dlg.note, satisfaction: dlg.satisfaction }, 'Penyelesaian dikonfirmasi.')} style={btn('#28a745')} data-testid="confirm-resolved">Konfirmasi</button>
        </Modal>
      )}
      {dlg?.kind === 'close' && (
        <Modal title={`Tutup ${dlg.t.ticketNumber}`} onClose={() => setDlg(null)} width={600}>
          <Grid>
            <FormField label="Kategori akar masalah *" basis="40%"><select value={dlg.rootCauseCategory} onChange={(e) => setDlg({ ...dlg, rootCauseCategory: e.target.value })} style={inputStyle} data-testid="cl-cat">{Object.entries(ROOT_CAUSE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Uraian akar masalah *" basis="100%"><input value={dlg.rootCause} onChange={(e) => setDlg({ ...dlg, rootCause: e.target.value })} style={inputStyle} data-testid="cl-cause" /></FormField>
            <FormField label="Tindakan pencegahan" basis="100%"><input value={dlg.preventiveAction} onChange={(e) => setDlg({ ...dlg, preventiveAction: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !dlg.rootCause.trim()} onClick={() => post(dlg.t, 'close', { rootCauseCategory: dlg.rootCauseCategory, rootCause: dlg.rootCause, preventiveAction: dlg.preventiveAction }, 'Ticket ditutup.')} style={btn('#28a745')} data-testid="confirm-close">Tutup ticket</button>
        </Modal>
      )}
    </div>
  );
}

function Report({ bad }) {
  const [f, setF] = useState({ from: addDaysStr(todayStr(), -90), to: todayStr() });
  const [r, setR] = useState(null);
  const run = async () => { try { setR(await api.get(`/crm/tickets/report?from=${f.from}&to=${f.to}`)); } catch (e) { bad(e.message); } };
  React.useEffect(() => { run(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const bars = (obj, labels) => Object.entries(obj).sort((a, b) => b[1] - a[1]);
  return (
    <div>
      <Grid>
        <FormField label="Dari" basis="18%"><input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button onClick={run} style={btn('#28a745')} data-testid="tkr-run">Tampilkan</button>
      {r && (
        <div style={{ marginTop: '12px' }}>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '12px' }}>
            <Kpi testid="tkr-created" label="Ticket dibuat" value={r.created} sub={`${r.open} masih terbuka · ${r.resolved} selesai`} />
            <Kpi testid="tkr-sla" label="Kepatuhan SLA" value={pctTxt(r.slaCompliancePct)} sub={`${r.slaBreached} terlewat`} />
            <Kpi testid="tkr-resp" label="Rata-rata respons pertama" value={hrs(r.avgFirstResponseHours)} />
            <Kpi testid="tkr-res" label="Rata-rata penyelesaian" value={hrs(r.avgResolutionHours)} />
            <Kpi testid="tkr-esc" label="Eskalasi / dibuka ulang" value={`${r.escalated} / ${r.reopened}`} />
            <Kpi testid="tkr-sat" label="Kepuasan rata-rata" value={r.avgSatisfaction ? `${r.avgSatisfaction} / 5` : '-'} />
          </div>
          <Grid>
            <div style={{ flex: '1 1 260px' }}><b>Akar masalah (Pareto)</b><table style={tableStyle} data-testid="tkr-causes"><tbody>{bars(r.rootCauses).map(([k, v]) => <tr key={k}><td style={cell}>{ROOT_CAUSE[k] || k}</td><td style={cell}>{v}</td></tr>)}{Object.keys(r.rootCauses).length === 0 && <tr><td style={cell}>Belum ada ticket ditutup dengan akar masalah.</td></tr>}</tbody></table></div>
            <div style={{ flex: '1 1 220px' }}><b>Per kategori</b><table style={tableStyle}><tbody>{bars(r.byCategory).map(([k, v]) => <tr key={k}><td style={cell}>{CATEGORY[k] || k}</td><td style={cell}>{v}</td></tr>)}</tbody></table></div>
            <div style={{ flex: '1 1 220px' }}><b>Backlog terbuka per tim</b><table style={tableStyle}><tbody>{bars(r.openByTeam).map(([k, v]) => <tr key={k}><td style={cell}>{k || '-'}</td><td style={cell}>{v}</td></tr>)}</tbody></table></div>
          </Grid>
          <h4>Customer dengan keluhan berulang (≥ 2)</h4>
          <p style={{ fontSize: '13px' }}>{r.repeatCustomers.length === 0 ? 'Tidak ada.' : r.repeatCustomers.map((c) => `${c.name} (${c.count})`).join(' · ')}</p>
          <p style={{ fontSize: '12px', color: '#777' }}>Periode {fmtDate(r.from)} – {fmtDate(r.to)}.</p>
        </div>
      )}
    </div>
  );
}
