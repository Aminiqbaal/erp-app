import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { StatusBadge, btn, Field, inputStyle, panel, fmtDate, todayStr, isHRRole } from '../components/hrShared';

/** Checklist onboarding karyawan baru: administrasi, orientasi, pelatihan, pemberian akses, evaluasi. */
export default function OnboardingModule({ role }) {
  const canAdd = isHRRole(role);
  const [items, setItems] = useState([]);
  const [selId, setSelId] = useState(null);
  const [loading, setLoading] = useState(true);
  const [add, setAdd] = useState(null);

  const load = async () => {
    try { setItems(await api.get('/onboardings')); } catch (error) { console.error(error); } finally { setLoading(false); }
  };
  useEffect(() => { load(); }, []);

  const sel = items.find((o) => o.id === selId) || items[0];
  const toggle = async (o, t, done) => {
    let note = t.note || '';
    if (done) { const n = window.prompt(`Catatan penyelesaian "${t.title}" (opsional):`, note); if (n === null) return; note = n; }
    try { await api.post(`/onboardings/${o.id}/tasks/${t.id}`, { done, note }); await load(); } catch (error) { alert(error.message); }
  };
  const addTask = async (ev) => {
    ev.preventDefault();
    try { await api.post(`/onboardings/${sel.id}/tasks`, add); setAdd(null); await load(); } catch (error) { alert(error.message); }
  };

  const groups = {};
  (sel?.tasks || []).forEach((t) => { (groups[t.category] ||= []).push(t); });

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Onboarding Karyawan Baru</h2>
      {loading ? <div>Memuat...</div> : items.length === 0 ? (
        <div style={{ color: '#888' }}>Belum ada onboarding. Checklist dibuat otomatis saat kandidat direkrut di menu Recruitment.</div>
      ) : (
        <div style={{ display: 'flex', gap: '18px', flexWrap: 'wrap', alignItems: 'flex-start' }}>
          <div style={{ flex: '0 0 270px' }}>
            {items.map((o) => (
              <button key={o.id} onClick={() => setSelId(o.id)} data-testid={`onb-${o.employeeNo}`} style={{ display: 'block', width: '100%', textAlign: 'left', padding: '10px', marginBottom: '6px', cursor: 'pointer', borderRadius: '6px', background: sel?.id === o.id ? '#ffebee' : '#fff', border: sel?.id === o.id ? '2px solid #d32f2f' : '1px solid #ddd' }}>
                <b>{o.employeeName}</b> <span style={{ color: '#888', fontSize: '11px' }}>{o.employeeNo}</span>
                <div style={{ fontSize: '12px', color: '#666' }}>{o.position} · mulai {fmtDate(o.startDate)}</div>
                <div style={{ background: '#e9ecef', borderRadius: '4px', height: '8px', marginTop: '6px' }}><div style={{ width: `${o.progress}%`, height: '100%', background: o.progress === 100 ? '#28a745' : '#007bff', borderRadius: '4px' }} /></div>
                <div style={{ fontSize: '11px', color: '#666', marginTop: '2px' }}>{o.progress}% selesai</div>
              </button>
            ))}
          </div>
          {sel && (
            <div style={{ flex: '1 1 420px', minWidth: 0 }} data-testid="onb-detail">
              <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '8px' }}>
                <h3 style={{ margin: 0 }}>{sel.employeeName}</h3><StatusBadge status={sel.status} /><span style={{ fontSize: '13px', color: '#666' }}>{sel.progress}%</span>
                {canAdd && <button onClick={() => setAdd({ title: '', category: 'Lainnya', owner: 'HR', dueDate: todayStr() })} style={{ ...btn('#6c757d'), marginLeft: 'auto' }}>+ Tugas</button>}
              </div>
              {add && (
                <form onSubmit={addTask} style={panel}>
                  <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap' }}>
                    <Field label="Tugas *" basis="40%"><input required value={add.title} onChange={(e) => setAdd({ ...add, title: e.target.value })} style={inputStyle} /></Field>
                    <Field label="Kategori" basis="18%"><input value={add.category} onChange={(e) => setAdd({ ...add, category: e.target.value })} style={inputStyle} /></Field>
                    <Field label="Penanggung jawab" basis="18%"><input value={add.owner} onChange={(e) => setAdd({ ...add, owner: e.target.value })} style={inputStyle} /></Field>
                    <Field label="Tenggat" basis="18%"><input type="date" required value={add.dueDate} onChange={(e) => setAdd({ ...add, dueDate: e.target.value })} style={inputStyle} /></Field>
                  </div>
                  <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '7px 14px' }}>Tambah</button><button type="button" onClick={() => setAdd(null)} style={{ ...btn('#6c757d'), padding: '7px 14px' }}>Batal</button></div>
                </form>
              )}
              {Object.entries(groups).map(([cat, tasks]) => (
                <div key={cat} style={{ border: '1px solid #ddd', borderRadius: '6px', marginBottom: '10px', overflow: 'hidden' }}>
                  <div style={{ background: '#f5f5f5', padding: '7px 12px', fontWeight: 'bold', fontSize: '13px' }}>{cat}</div>
                  {tasks.map((t) => {
                    const overdue = !t.done && t.dueDate < todayStr();
                    return (
                      <label key={t.id} style={{ display: 'flex', alignItems: 'flex-start', gap: '10px', padding: '7px 12px', borderTop: '1px solid #eee', fontSize: '13px', cursor: 'pointer' }}>
                        <input type="checkbox" data-testid={`task-${t.id}`} checked={!!t.done} onChange={(e) => toggle(sel, t, e.target.checked)} style={{ marginTop: '3px' }} />
                        <span style={{ flex: 1, textDecoration: t.done ? 'line-through' : 'none', color: t.done ? '#888' : '#222' }}>
                          {t.title}
                          <span style={{ display: 'block', fontSize: '11px', color: overdue ? '#d32f2f' : '#888' }}>PJ: {t.owner} · tenggat {fmtDate(t.dueDate)}{overdue ? ' (terlambat)' : ''}{t.done && t.doneBy ? ` · selesai oleh ${t.doneBy}` : ''}{t.note ? ` · ${t.note}` : ''}</span>
                        </span>
                      </label>
                    );
                  })}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
