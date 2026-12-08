import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { btn } from '../components/hrShared';

const ROLE_OPTIONS = [
  ['super_admin', 'Super Admin'],
  ['admin', 'Admin'],
  ['manager', 'Manager'],
  ['staff', 'Staff'],
  ['karyawan', 'Karyawan'],
];

const fmtDateTime = (v) => {
  if (!v) return '-';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '-';
  return `${d.toLocaleDateString('id-ID')} ${d.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })}`;
};

/**
 * Persetujuan pendaftaran user (Super Admin).
 * Pendaftar mandiri berstatus "menunggu" dan belum punya role. Super Admin memilih role lalu menyetujui,
 * atau menolak. Pendaftar yang ditolak dapat disetujui ulang.
 */
export default function UserRegistrationModule({ onChanged }) {
  const [items, setItems] = useState([]);
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState('pending');
  const [choice, setChoice] = useState({}); // id -> role yang dipilih
  const [busyId, setBusyId] = useState(null);

  const fetchItems = async () => {
    try {
      setItems(await api.get('/registrations?status=all'));
    } catch (error) {
      console.error('Gagal mengambil pendaftar:', error);
      alert(error.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchItems();
  }, []);

  const afterChange = async () => {
    await fetchItems();
    if (onChanged) onChanged();
  };

  const approve = async (u) => {
    const role = choice[u.id];
    if (!role) return alert('Pilih role untuk pendaftar ini terlebih dahulu.');
    const label = ROLE_OPTIONS.find(([v]) => v === role)?.[1] || role;
    if (!window.confirm(`Setujui ${u.name || u.email} sebagai ${label}?`)) return;
    setBusyId(u.id);
    try {
      await api.post(`/registrations/${u.id}/approve`, { role_name: role });
      await afterChange();
    } catch (error) {
      alert(error.message);
      fetchItems();
    } finally {
      setBusyId(null);
    }
  };

  const reject = async (u) => {
    const note = window.prompt(`Alasan menolak pendaftaran ${u.name || u.email} (boleh dikosongkan):`);
    if (note === null) return;
    setBusyId(u.id);
    try {
      await api.post(`/registrations/${u.id}/reject`, { note });
      await afterChange();
    } catch (error) {
      alert(error.message);
      fetchItems();
    } finally {
      setBusyId(null);
    }
  };

  const pendingCount = items.filter((i) => i.status === 'pending').length;
  const rejectedCount = items.filter((i) => i.status === 'rejected').length;
  const shown = items.filter((i) => i.status === tab);

  const tabBtn = (id, label, n) => (
    <button
      onClick={() => setTab(id)}
      style={{ padding: '8px 16px', border: 'none', borderBottom: tab === id ? '3px solid #d32f2f' : '3px solid transparent', background: 'transparent', cursor: 'pointer', fontWeight: tab === id ? 'bold' : 'normal', color: tab === id ? '#d32f2f' : '#333' }}
    >
      {label} <span style={{ background: id === 'pending' && n > 0 ? '#d32f2f' : '#999', color: '#fff', borderRadius: '10px', padding: '1px 7px', fontSize: '11px' }}>{n}</span>
    </button>
  );

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>User Registration</h2>
      <p style={{ fontSize: '13px', color: '#666', marginTop: 0 }}>
        Pengguna yang mendaftar sendiri belum bisa memakai sistem sampai Anda menyetujui dan menetapkan role-nya.
      </p>
      <div style={{ borderBottom: '1px solid #ddd', marginBottom: '16px' }}>
        {tabBtn('pending', 'Menunggu persetujuan', pendingCount)}
        {tabBtn('rejected', 'Ditolak', rejectedCount)}
      </div>

      <table border="1" cellPadding="10" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
        <thead>
          <tr style={{ background: '#eee' }}>
            <th>Nama</th>
            <th>Email</th>
            <th>Waktu Daftar</th>
            <th>Role yang diberikan</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {loading ? (
            <tr><td colSpan={5} style={{ textAlign: 'center' }}>Memuat...</td></tr>
          ) : shown.length === 0 ? (
            <tr><td colSpan={5} style={{ textAlign: 'center', color: '#888' }}>{tab === 'pending' ? 'Tidak ada pendaftar yang menunggu persetujuan.' : 'Tidak ada pendaftaran yang ditolak.'}</td></tr>
          ) : (
            shown.map((u) => (
              <tr key={u.id} style={{ verticalAlign: 'top' }}>
                <td><b>{u.name || '-'}</b></td>
                <td>
                  {u.email}
                  {u.status === 'rejected' && u.rejection_note ? <div style={{ fontSize: '11px', color: '#a94442', marginTop: '3px' }}>Ditolak: “{u.rejection_note}”</div> : null}
                </td>
                <td>{fmtDateTime(u.created_at)}</td>
                <td>
                  <select value={choice[u.id] || ''} onChange={(e) => setChoice({ ...choice, [u.id]: e.target.value })} style={{ padding: '6px' }} aria-label={`Role untuk ${u.email}`}>
                    <option value="">-- Pilih role --</option>
                    {ROLE_OPTIONS.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
                  </select>
                </td>
                <td>
                  <button disabled={busyId === u.id} onClick={() => approve(u)} style={btn('#28a745')}>Setujui</button>
                  {u.status === 'pending' && <button disabled={busyId === u.id} onClick={() => reject(u)} style={btn('#dc3545')}>Tolak</button>}
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}
