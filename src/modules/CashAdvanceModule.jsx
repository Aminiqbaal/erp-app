import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { rupiah, fmtDate, StatusBadge, DecisionInfo, btn } from '../components/hrShared';

const inputStyle = { width: '100%', padding: '8px', boxSizing: 'border-box' };

/**
 * Kas bon (piutang karyawan).
 * - Karyawan: mengajukan & membatalkan (selama pending), melihat saldo cicilan.
 * - Manager : menyetujui / menolak.
 * - Admin   : hanya melihat.
 * Cicilan kas bon yang disetujui dipotong otomatis saat Penggajian difinalisasi.
 */
export default function CashAdvanceModule({ role }) {
  const isManager = role === 'manager';
  const canSeeAll = isManager || role === 'admin' || role === 'super_admin'; // sama dengan aturan server
  const isKaryawan = !canSeeAll; // peminta: karyawan/staff yang memiliki menu ini

  const [items, setItems] = useState([]);
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState({ amount: '', installments: '1', reason: '' });
  const [saving, setSaving] = useState(false);
  const [onlyPending, setOnlyPending] = useState(false);

  const fetchItems = async () => {
    try {
      setItems(await api.get('/cash-advances'));
    } catch (error) {
      console.error('Gagal mengambil kas bon:', error);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchItems();
  }, []);

  const amountNum = Number(form.amount);
  const instNum = Number(form.installments);
  const amountOk = form.amount !== '' && Number.isInteger(amountNum) && amountNum > 0;
  const instOk = Number.isInteger(instNum) && instNum >= 1 && instNum <= 12;
  const perMonth = amountOk && instOk ? Math.ceil(amountNum / instNum) : 0;

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!amountOk) return alert('Jumlah kas bon harus bilangan bulat lebih dari 0.');
    if (!instOk) return alert('Lama cicilan harus 1 sampai 12 bulan.');
    if (!form.reason.trim()) return alert('Alasan pengajuan wajib diisi.');
    setSaving(true);
    try {
      await api.post('/cash-advances', { amount: amountNum, installments: instNum, reason: form.reason });
      setForm({ amount: '', installments: '1', reason: '' });
      alert('Pengajuan kas bon terkirim, menunggu persetujuan Manager.');
      fetchItems();
    } catch (error) {
      alert(error.message);
    } finally {
      setSaving(false);
    }
  };

  const act = async (id, action, body = {}) => {
    try {
      await api.post(`/cash-advances/${id}/${action}`, body);
      fetchItems();
    } catch (error) {
      alert(error.message);
      fetchItems();
    }
  };

  const approve = (it) => {
    if (window.confirm(`Setujui kas bon ${rupiah(it.amount)} untuk ${it.userName}?`)) act(it.id, 'approve');
  };
  const reject = (it) => {
    const note = window.prompt(`Alasan menolak kas bon ${it.userName}:`);
    if (note === null) return;
    if (!note.trim()) return alert('Alasan penolakan wajib diisi.');
    act(it.id, 'reject', { note });
  };
  const cancel = (it) => {
    if (window.confirm('Batalkan pengajuan kas bon ini?')) act(it.id, 'cancel');
  };

  const shown = onlyPending ? items.filter((i) => i.status === 'pending') : items;
  const pendingCount = items.filter((i) => i.status === 'pending').length;
  const outstanding = items.filter((i) => i.status === 'approved').reduce((s, i) => s + Number(i.remaining || 0), 0);
  const cols = canSeeAll ? 8 : 7;

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Kas Bon (Piutang Karyawan)</h2>

      {isKaryawan && (
        <form onSubmit={handleSubmit} style={{ background: '#f9f9f9', padding: '18px', borderRadius: '8px', border: '1px solid #ddd', marginBottom: '20px' }}>
          <h3 style={{ marginTop: 0 }}>Ajukan Kas Bon</h3>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '15px' }}>
            <div style={{ flexBasis: '30%', flexGrow: 1 }}>
              <label style={{ display: 'block', marginBottom: '5px' }}><b>Jumlah (Rp):</b></label>
              <input type="number" min="1" step="1" value={form.amount} onChange={(e) => setForm({ ...form, amount: e.target.value })} style={{ ...inputStyle, border: form.amount !== '' && !amountOk ? '2px solid #d32f2f' : '1px solid #999' }} />
            </div>
            <div style={{ flexBasis: '30%', flexGrow: 1 }}>
              <label style={{ display: 'block', marginBottom: '5px' }}><b>Dicicil (bulan, 1-12):</b></label>
              <input type="number" min="1" max="12" step="1" value={form.installments} onChange={(e) => setForm({ ...form, installments: e.target.value })} style={{ ...inputStyle, border: !instOk ? '2px solid #d32f2f' : '1px solid #999' }} />
              {perMonth > 0 && <div style={{ fontSize: '12px', color: '#555', marginTop: '4px' }}>Potongan gaji ± {rupiah(perMonth)} per bulan</div>}
            </div>
            <div style={{ flexBasis: '100%' }}>
              <label style={{ display: 'block', marginBottom: '5px' }}><b>Alasan:</b></label>
              <textarea value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} rows={2} style={{ ...inputStyle, fontFamily: 'inherit' }} />
            </div>
          </div>
          <button type="submit" disabled={saving} style={{ marginTop: '12px', background: '#007bff', color: '#fff', padding: '9px 18px', border: 'none', fontWeight: 'bold', borderRadius: '4px', cursor: 'pointer' }}>
            {saving ? 'Mengirim...' : 'Kirim Pengajuan'}
          </button>
        </form>
      )}

      <div style={{ display: 'flex', gap: '16px', alignItems: 'center', marginBottom: '10px', flexWrap: 'wrap' }}>
        <h3 style={{ margin: 0 }}>{isKaryawan ? 'Pengajuan Saya' : 'Daftar Pengajuan Kas Bon'}</h3>
        {isManager && pendingCount > 0 && <span style={{ background: '#fff3cd', color: '#856404', padding: '3px 10px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold' }}>{pendingCount} menunggu persetujuan</span>}
        <span style={{ fontSize: '13px', color: '#555' }}>Sisa kas bon berjalan: <b>{rupiah(outstanding)}</b></span>
        {canSeeAll && (
          <label style={{ marginLeft: 'auto', fontSize: '13px' }}>
            <input type="checkbox" checked={onlyPending} onChange={(e) => setOnlyPending(e.target.checked)} /> Hanya yang menunggu
          </label>
        )}
      </div>

      <table border="1" cellPadding="9" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
        <thead>
          <tr style={{ background: '#eee' }}>
            {canSeeAll && <th>Karyawan</th>}
            <th>Tanggal</th>
            <th>Jumlah</th>
            <th>Cicilan</th>
            <th>Saldo</th>
            <th>Alasan</th>
            <th>Status</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {loading ? (
            <tr><td colSpan={cols} style={{ textAlign: 'center' }}>Memuat...</td></tr>
          ) : shown.length === 0 ? (
            <tr><td colSpan={cols} style={{ textAlign: 'center' }}>Belum ada pengajuan kas bon.</td></tr>
          ) : (
            shown.map((it) => (
              <tr key={it.id} style={{ verticalAlign: 'top' }}>
                {canSeeAll && <td><b>{it.userName}</b><div style={{ fontSize: '11px', color: '#666' }}>{it.userEmail}</div></td>}
                <td>{fmtDate(it.requestDate)}</td>
                <td style={{ textAlign: 'right' }}>{rupiah(it.amount)}</td>
                <td>{it.installments}× {rupiah(it.installmentAmount)}</td>
                <td style={{ textAlign: 'right' }}>{it.status === 'approved' || it.status === 'lunas' ? rupiah(it.remaining) : '-'}</td>
                <td style={{ maxWidth: '240px' }}>{it.reason}</td>
                <td><StatusBadge status={it.status} /><DecisionInfo item={it} /></td>
                <td>
                  {it.status === 'pending' && isManager && (
                    <>
                      <button onClick={() => approve(it)} style={btn('#28a745')}>Setujui</button>
                      <button onClick={() => reject(it)} style={btn('#dc3545')}>Tolak</button>
                    </>
                  )}
                  {it.status === 'pending' && isKaryawan && <button onClick={() => cancel(it)} style={btn('#6c757d')}>Batalkan</button>}
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}
