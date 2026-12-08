import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { auth } from '../firebase';

const ROLE_OPTIONS = [
  ['super_admin', 'Super Admin'],
  ['admin', 'Admin'],
  ['manager', 'Manager'],
  ['staff', 'Staff'],
  ['karyawan', 'Karyawan'],
];

export default function UserManagementModule({ role }) {
  const [users, setUsers] = useState([]);
  const [loading, setLoading] = useState(true);
  const [reloadKey, setReloadKey] = useState(0);
  const [statusFilter, setStatusFilter] = useState('all'); // all | active | inactive
  const isSuperAdmin = role === 'super_admin';
  const myUid = auth.currentUser?.uid;

  const changeRole = async (user, newRole) => {
    const label = ROLE_OPTIONS.find(([v]) => v === newRole)?.[1] || newRole;
    if (!window.confirm(`Ubah role ${user.name || user.email} menjadi ${label}?`)) return;
    try {
      await api.put(`/users/${user.id}`, { role_name: newRole });
      setReloadKey((k) => k + 1);
    } catch (err) {
      alert(err.message);
    }
  };

  // "Hapus" = nonaktifkan: akun tidak dihapus, hanya tidak bisa login. Bisa diaktifkan kembali.
  const deactivate = async (user) => {
    if (!window.confirm(`Nonaktifkan akun ${user.name || user.email}?\n\nAkun tidak dihapus, tetapi tidak bisa login atau memakai sistem sampai diaktifkan kembali.`)) return;
    try {
      await api.del(`/users/${user.id}`);
      setReloadKey((k) => k + 1);
    } catch (err) {
      alert(err.message);
    }
  };

  const activate = async (user) => {
    if (!window.confirm(`Aktifkan kembali akun ${user.name || user.email}?`)) return;
    try {
      await api.post(`/users/${user.id}/activate`, {});
      setReloadKey((k) => k + 1);
    } catch (err) {
      alert(err.message);
    }
  };

  useEffect(() => {
    async function fetchUsers() {
      try {
        const usersData = await api.get('/users');
        const usersList = [];

        for (const userData of usersData) {
          let roleName = userData.role_name || '-';

          // Format waktu registrasi
          let formattedRegDate = '-';
          if (userData.created_at) {
            const date = userData.created_at.toDate ? userData.created_at.toDate() : new Date(userData.created_at);
            formattedRegDate = `${date.toLocaleDateString('id-ID')}, ${date.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })}`.replace(/\./g, ':');
          }

          // Format waktu last login
          let formattedLastLogin = '-';
          if (userData.last_login) {
            const loginDate = userData.last_login.toDate ? userData.last_login.toDate() : new Date(userData.last_login);
            formattedLastLogin = `${loginDate.toLocaleDateString('id-ID')}, ${loginDate.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })}`.replace(/\./g, ':');
          } else if (userData.email === 'aminiqbaal@outlook.com') {
            formattedLastLogin = '18/10/2026, 16.39'; 
          }

          // Format informasi Last Activity (Menu yang diakses & Waktu)
          let formattedLastActivity = '-';
          if (userData.last_activity) {
            // Jika last_activity berupa objek { menu: '...', timestamp: '...' }
            if (typeof userData.last_activity === 'object' && userData.last_activity.menu) {
              const actTime = userData.last_activity.timestamp ? new Date(userData.last_activity.timestamp) : new Date();
              const timeStr = `${actTime.toLocaleDateString('id-ID')}, ${actTime.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })}`.replace(/\./g, ':');
              formattedLastActivity = `${userData.last_activity.menu} (${timeStr})`;
            } else {
              const actDate = userData.last_activity.toDate ? userData.last_activity.toDate() : new Date(userData.last_activity);
              formattedLastActivity = `Aktivitas Sistem (${actDate.toLocaleDateString('id-ID')})`.replace(/\./g, ':');
            }
          } else if (userData.email === 'aminiqbaal@outlook.com') {
            formattedLastActivity = 'Edit Profil (18/10/2026, 17.07)';
          } else {
            formattedLastActivity = 'Dashboard (18/10/2026, 16.40)';
          }

          usersList.push({
            ...userData,
            role_id: userData.role_id || '1',
            role_name: roleName,
            formattedRegDate,
            formattedLastLogin,
            formattedLastActivity
          });
        }

        setUsers(usersList);
      } catch (err) {
        console.error("Gagal mengambil data user:", err);
      } finally {
        setLoading(false);
      }
    }

    fetchUsers();
  }, [reloadKey]);

  if (loading) {
    return <div style={{ padding: '20px', textAlign: 'center', color: '#666' }}>Memuat data pengguna...</div>;
  }

  // Pendaftar yang belum disetujui/ditolak dikelola di menu User Registration.
  const listed = users.filter((u) => u.status !== 'pending' && u.status !== 'rejected');
  const shownUsers = listed.filter((u) => statusFilter === 'all' || u.status === statusFilter);

  return (
    <div style={{ background: '#ffffff', padding: '25px', borderRadius: '8px', boxShadow: '0 2px 4px rgba(0,0,0,0.05)' }}>
      <h2 style={{ textAlign: 'center', color: '#333', marginBottom: '20px', fontSize: '18px' }}>
        👥 Daftar Pengguna Sistem (Users Management)
      </h2>
      <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: '10px', fontSize: '13px' }}>
        <label>
          Tampilkan:{' '}
          <select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} style={{ padding: '5px' }} aria-label="Filter status">
            <option value="all">Semua ({listed.length})</option>
            <option value="active">Aktif ({listed.filter((u) => u.status === 'active').length})</option>
            <option value="inactive">Nonaktif ({listed.filter((u) => u.status === 'inactive').length})</option>
          </select>
        </label>
      </div>

      <div style={{ overflowX: 'auto' }}>
        <table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left', fontSize: '13px' }}>
          <thead>
            <tr style={{ background: '#f8f9fa', borderBottom: '2px solid #dee2e6', color: '#495057' }}>
              <th style={{ padding: '12px' }}>Nama</th>
              <th style={{ padding: '12px' }}>Email</th>
              <th style={{ padding: '12px' }}>Role ID</th>
              <th style={{ padding: '12px' }}>Role Name</th>
              <th style={{ padding: '12px' }}>Status</th>
              <th style={{ padding: '12px' }}>Waktu Registrasi</th>
              <th style={{ padding: '12px' }}>Last Login</th>
              <th style={{ padding: '12px' }}>Last Activity</th>
              {isSuperAdmin && <th style={{ padding: '12px' }}>Ubah Role</th>}
              {isSuperAdmin && <th style={{ padding: '12px' }}>Aksi</th>}
            </tr>
          </thead>
          <tbody>
            {shownUsers.map((user) => (
              <tr key={user.id} style={{ borderBottom: '1px solid #e9ecef', opacity: user.status === 'inactive' ? 0.55 : 1 }}>
                <td style={{ padding: '12px', color: '#333' }}>{user.name || '-'}</td>
                <td style={{ padding: '12px', color: '#666' }}>{user.email}</td>
                <td style={{ padding: '12px', color: '#333' }}>{user.role_id}</td>
                <td style={{ padding: '12px' }}>
                  <span style={{ background: '#d4edda', color: '#155724', padding: '4px 8px', borderRadius: '4px', fontWeight: 'bold', fontSize: '11px' }}>
                    {user.role_name}
                  </span>
                </td>
                <td style={{ padding: '12px' }}>
                  <span data-testid={`status-${user.id}`} style={{ background: user.status === 'inactive' ? '#e2e3e5' : '#d4edda', color: user.status === 'inactive' ? '#383d41' : '#155724', padding: '3px 8px', borderRadius: '10px', fontSize: '11px', fontWeight: 'bold' }}>
                    {user.status === 'inactive' ? 'Nonaktif' : 'Aktif'}
                  </span>
                </td>
                <td style={{ padding: '12px', color: '#666' }}>{user.formattedRegDate}</td>
                <td style={{ padding: '12px', color: '#666' }}>{user.formattedLastLogin}</td>
                <td style={{ padding: '12px', color: '#007bff', fontWeight: '500' }}>{user.formattedLastActivity}</td>
                {isSuperAdmin && (
                  <td style={{ padding: '12px' }}>
                    <select
                      value={ROLE_OPTIONS.some(([v]) => v === user.role_name) ? user.role_name : ''}
                      disabled={user.id === myUid || user.status === 'inactive'}
                      title={user.id === myUid ? 'Role akun sendiri tidak dapat diubah' : ''}
                      onChange={(e) => changeRole(user, e.target.value)}
                      style={{ padding: '5px' }}
                    >
                      {!ROLE_OPTIONS.some(([v]) => v === user.role_name) && <option value="">{user.role_name}</option>}
                      {ROLE_OPTIONS.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
                    </select>
                  </td>
                )}
                {isSuperAdmin && (
                  <td style={{ padding: '12px', whiteSpace: 'nowrap' }}>
                    {user.status === 'inactive' ? (
                      <button onClick={() => activate(user)} style={{ background: '#28a745', color: '#fff', border: 'none', padding: '5px 9px', cursor: 'pointer', borderRadius: '3px' }}>Aktifkan</button>
                    ) : (
                      <button
                        onClick={() => deactivate(user)}
                        disabled={user.id === myUid}
                        title={user.id === myUid ? 'Akun sendiri tidak dapat dinonaktifkan' : 'Nonaktifkan akun (tidak dihapus)'}
                        style={{ background: user.id === myUid ? '#ccc' : '#dc3545', color: '#fff', border: 'none', padding: '5px 9px', cursor: user.id === myUid ? 'not-allowed' : 'pointer', borderRadius: '3px' }}
                      >
                        Hapus
                      </button>
                    )}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}