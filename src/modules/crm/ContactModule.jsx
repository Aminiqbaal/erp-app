import React, { useState } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, inputStyle, cell, headCell, tableStyle, fmtDate, normRole } from '../procurement/procShared';
import { FilterBar, matches } from '../sales/salesShared';
import { Kpi, CHANNEL, api, btn, todayStr, addDaysStr, pctTxt } from './crmShared';

const REF = { customer: 'Customer', lead: 'Lead', opportunity: 'Peluang' };
const AGENDA = { contact: 'Catatan kontak', lead: 'Lead', opportunity: 'Peluang', retention: 'Retensi' };
const blank = () => ({ refType: 'customer', refId: '', date: todayStr(), channel: 'call', topic: '', summary: '', outcome: '', visibility: 'team', fuOn: false, fuDate: addDaysStr(todayStr(), 3), fuOwner: '', fuNote: '' });

// 8.2 Customer Contact History
export default function ContactModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [tab, setTab] = useState('history');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="contact-module">
      <h2 style={{ marginTop: 0 }}>💬 Customer Contact History</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Riwayat interaksi dengan pelanggan, lead, dan peluang — tanggal, kanal, topik, hasil, dan tindak lanjut — agar seluruh tim memahami komunikasi sebelumnya.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['history', 'Riwayat'], ['agenda', 'Agenda Tindak Lanjut'], ...(mgr ? [['eval', 'Evaluasi Aktivitas']] : [])]} value={tab} onChange={setTab} />
      {tab === 'history' && <History role={role} ok={ok} bad={bad} />}
      {tab === 'agenda' && <Agenda />}
      {tab === 'eval' && <Evaluation bad={bad} />}
    </div>
  );
}

function History({ role, ok, bad }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const { data: list, reload, loading } = useData('/crm/contacts');
  const { data: customers } = useData('/customers');
  const { data: leads } = useData('/crm/leads');
  const { data: opps } = useData('/crm/opportunities');
  const [q, setQ] = useState('');
  const [rt, setRt] = useState('');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const rows = list.filter((c) => (!rt || c.refType === rt) && matches(c, q, ['refName', 'topic', 'summary', 'createdByName']));
  const targets = (type) => (type === 'customer' ? customers.map((c) => [c.id, `${c.code} — ${c.name}`])
    : type === 'lead' ? leads.map((l) => [l.id, `${l.leadNumber} — ${l.company || l.name}`]) : opps.map((o) => [o.id, `${o.oppNumber} — ${o.name}`]));
  const open = (c) => setForm(c ? {
    id: c.id, refType: c.refType, refId: c.refId, date: c.date, channel: c.channel, topic: c.topic, summary: c.summary, outcome: c.outcome || '', visibility: c.visibility || 'team',
    fuOn: !!c.followUp, fuDate: c.followUp?.dueDate || addDaysStr(todayStr(), 3), fuOwner: c.followUp?.ownerName || '', fuNote: c.followUp?.note || '',
  } : blank());
  const save = async () => {
    setBusy(true);
    const body = { refType: form.refType, refId: form.refId, date: form.date, channel: form.channel, topic: form.topic, summary: form.summary, outcome: form.outcome, visibility: form.visibility, followUp: form.fuOn ? { dueDate: form.fuDate, ownerName: form.fuOwner, note: form.fuNote } : null };
    try { if (form.id) await api.put(`/crm/contacts/${form.id}`, body); else await api.post('/crm/contacts', body); setForm(null); ok('Catatan interaksi disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const done = async (c) => { const n = window.prompt('Hasil tindak lanjut (opsional):', ''); if (n === null) return; try { await api.post(`/crm/contacts/${c.id}/followup-done`, { note: n }); ok('Tindak lanjut selesai.'); await reload(); } catch (e) { bad(e.message); } };
  const del = async (c) => { if (!window.confirm('Hapus catatan ini?')) return; try { await api.del(`/crm/contacts/${c.id}`); ok('Catatan dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const today = todayStr();
  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-contact">+ Catat interaksi</button>
      <FilterBar q={q} setQ={setQ} status={rt} setStatus={setRt} statuses={Object.entries(REF)} placeholder="Cari nama / topik / ringkasan…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Tanggal</th><th style={headCell}>Dengan</th><th style={headCell}>Kanal</th><th style={headCell}>Topik & ringkasan</th><th style={headCell}>Hasil</th><th style={headCell}>Tindak lanjut</th><th style={headCell}>Dicatat oleh</th><th style={headCell} /></tr></thead>
            <tbody>
              {rows.map((c) => (
                <tr key={c.id} data-testid={`contact-row-${c.topic}`}>
                  <td style={cell}>{fmtDate(c.date)}</td><td style={cell}><b>{c.refName}</b><div style={{ fontSize: '11px', color: '#777' }}>{REF[c.refType]}{c.visibility === 'private' ? ' · 🔒 private' : ''}</div></td>
                  <td style={cell}>{CHANNEL[c.channel]}</td><td style={cell}><b>{c.topic}</b><div style={{ fontSize: '12px', color: '#555' }}>{c.summary}</div></td><td style={cell}>{c.outcome || '-'}</td>
                  <td style={cell}>{c.followUp ? (c.followUp.done ? <span style={{ color: '#155724' }}>✔ selesai{c.followUp.doneNote ? ` — ${c.followUp.doneNote}` : ''}</span> : <span style={{ color: c.followUp.dueDate < today ? '#a71d2a' : undefined }}>{fmtDate(c.followUp.dueDate)} · {c.followUp.ownerName}<div style={{ fontSize: '12px' }}>{c.followUp.note}</div><button onClick={() => done(c)} style={btn('#28a745')} data-testid={`fu-done-${c.topic}`}>Selesai</button></span>) : '-'}</td>
                  <td style={cell}>{c.createdByName}</td>
                  <td style={cell}>{(mgr || true) && <><button onClick={() => open(c)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(c)} style={btn('#dc3545')}>Hapus</button></>}</td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada catatan interaksi.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      {form && (
        <Modal title={form.id ? 'Ubah catatan interaksi' : 'Catat interaksi'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Dengan *" basis="18%"><select value={form.refType} onChange={(e) => setForm({ ...form, refType: e.target.value, refId: '' })} style={inputStyle} data-testid="ct-reftype">{Object.entries(REF).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Nama *" basis="45%"><select value={form.refId} onChange={(e) => setForm({ ...form, refId: e.target.value })} style={inputStyle} data-testid="ct-ref"><option value="">— pilih —</option>{targets(form.refType).map(([id, t]) => <option key={id} value={id}>{t}</option>)}</select></FormField>
            <FormField label="Tanggal" basis="16%"><input type="date" max={todayStr()} value={form.date} onChange={(e) => setForm({ ...form, date: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kanal" basis="16%"><select value={form.channel} onChange={(e) => setForm({ ...form, channel: e.target.value })} style={inputStyle}>{['call', 'email', 'meeting', 'whatsapp', 'visit', 'other'].map((k) => <option key={k} value={k}>{CHANNEL[k]}</option>)}</select></FormField>
            <FormField label="Topik *" basis="45%"><input value={form.topic} onChange={(e) => setForm({ ...form, topic: e.target.value })} style={inputStyle} data-testid="ct-topic" /></FormField>
            <FormField label="Visibilitas" basis="22%"><select value={form.visibility} onChange={(e) => setForm({ ...form, visibility: e.target.value })} style={inputStyle}><option value="team">Seluruh tim CRM</option><option value="private">Private (saya & Manager)</option></select></FormField>
            <FormField label="Ringkasan percakapan *" basis="100%"><textarea value={form.summary} onChange={(e) => setForm({ ...form, summary: e.target.value })} style={{ ...inputStyle, minHeight: '64px' }} data-testid="ct-summary" /></FormField>
            <FormField label="Hasil" basis="100%"><input value={form.outcome} onChange={(e) => setForm({ ...form, outcome: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <label style={{ display: 'block', margin: '8px 0' }}><input type="checkbox" checked={form.fuOn} onChange={(e) => setForm({ ...form, fuOn: e.target.checked })} data-testid="ct-fu-on" /> Tetapkan tindak lanjut</label>
          {form.fuOn && (
            <Grid>
              <FormField label="Tenggat" basis="22%"><input type="date" value={form.fuDate} onChange={(e) => setForm({ ...form, fuDate: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Penanggung jawab" basis="25%"><input value={form.fuOwner} placeholder="default: Anda" onChange={(e) => setForm({ ...form, fuOwner: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Tindak lanjut *" basis="45%"><input value={form.fuNote} onChange={(e) => setForm({ ...form, fuNote: e.target.value })} style={inputStyle} data-testid="ct-fu-note" /></FormField>
            </Grid>
          )}
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-contact">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}
    </div>
  );
}

function Agenda() {
  const { data: items, loading } = useData('/crm/agenda');
  const [owner, setOwner] = useState('');
  const rows = items.filter((i) => !owner || (i.ownerName || '').toLowerCase().includes(owner.toLowerCase()));
  return (
    <div>
      <input value={owner} onChange={(e) => setOwner(e.target.value)} placeholder="Filter penanggung jawab…" style={{ ...inputStyle, width: '260px', margin: '8px 0' }} />
      {loading ? <p>Memuat…</p> : (
        <table style={tableStyle} data-testid="agenda-table">
          <thead><tr><th style={headCell}>Tenggat</th><th style={headCell}>Jenis</th><th style={headCell}>Dengan</th><th style={headCell}>Tindakan</th><th style={headCell}>PIC</th></tr></thead>
          <tbody>
            {rows.map((i) => (
              <tr key={`${i.type}-${i.id}`} style={{ background: i.overdue ? '#fff4f4' : undefined }}>
                <td style={cell}>{fmtDate(i.dueDate)}{i.overdue ? <div style={{ color: '#a71d2a', fontSize: '11px', fontWeight: 'bold' }}>Terlambat</div> : null}</td>
                <td style={cell}>{AGENDA[i.type]}</td><td style={cell}>{i.name}<div style={{ fontSize: '11px', color: '#777' }}>{i.ref}</div></td><td style={cell}>{i.note || '-'}</td><td style={cell}>{i.ownerName || '-'}</td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td style={cell} colSpan={5}>Tidak ada tindak lanjut terbuka.</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Evaluation({ bad }) {
  const [f, setF] = useState({ from: `${todayStr().slice(0, 7)}-01`, to: todayStr() });
  const [res, setRes] = useState(null);
  const run = async () => { try { setRes(await api.get(`/crm/contacts/summary?from=${f.from}&to=${f.to}`)); } catch (e) { bad(e.message); } };
  React.useEffect(() => { run(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div>
      <Grid>
        <FormField label="Dari" basis="18%"><input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button onClick={run} style={btn('#28a745')} data-testid="eval-run">Tampilkan</button>
      {res && (
        <div style={{ marginTop: '12px' }}>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '12px' }}>
            <Kpi testid="ev-total" label="Interaksi tercatat" value={res.total} />
            <Kpi testid="ev-contacted" label="Customer dihubungi" value={`${res.customersContacted} / ${res.activeCustomers}`} />
            <Kpi testid="ev-fu" label="Tindak lanjut selesai" value={pctTxt(res.followUpDoneRate)} sub={`${res.followUpDone} selesai · ${res.followUpOpen} terbuka · ${res.followUpOverdue} terlambat`} />
          </div>
          <Grid>
            <div style={{ flex: '1 1 300px' }}><b>Per petugas</b><table style={tableStyle}><tbody>{Object.entries(res.byUser).sort((a, b) => b[1] - a[1]).map(([k, v]) => <tr key={k}><td style={cell}>{k}</td><td style={cell}>{v}</td></tr>)}</tbody></table></div>
            <div style={{ flex: '1 1 300px' }}><b>Per kanal</b><table style={tableStyle}><tbody>{Object.entries(res.byChannel).sort((a, b) => b[1] - a[1]).map(([k, v]) => <tr key={k}><td style={cell}>{CHANNEL[k] || k}</td><td style={cell}>{v}</td></tr>)}</tbody></table></div>
          </Grid>
          <h4>Customer aktif tanpa interaksi pada periode ini{res.silentCustomers.length === 50 ? ' (50 pertama)' : ''}</h4>
          <p style={{ fontSize: '13px' }}>{res.silentCustomers.length === 0 ? 'Semua customer aktif dihubungi.' : res.silentCustomers.map((c) => `${c.code} ${c.name}`).join(' · ')}</p>
        </div>
      )}
    </div>
  );
}
