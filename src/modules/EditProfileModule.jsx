import React, { useState, useEffect } from 'react';
import { auth } from '../firebase';
import { api } from '../api';
import { updatePassword, EmailAuthProvider, reauthenticateWithCredential } from 'firebase/auth';

export default function EditProfileModule() {
  const currentUser = auth.currentUser;

  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [roleName, setRoleName] = useState('');

  const [isEditing, setIsEditing] = useState(false);
  const [isChangingPassword, setIsChangingPassword] = useState(false);
  
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');

  const [showCurrentPassword, setShowCurrentPassword] = useState(false);
  const [showNewPassword, setShowNewPassword] = useState(false);
  const [showConfirmPassword, setShowConfirmPassword] = useState(false);

  const [toast, setToast] = useState({ show: false, message: '', type: 'success' });
  const [confirmModal, setConfirmModal] = useState({ show: false, type: '', action: null });
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [fetching, setFetching] = useState(true);

  const [initialName, setInitialName] = useState('');

  const showToast = (message, type = 'success') => {
    setToast({ show: true, message, type });
    setTimeout(() => {
      setToast({ show: false, message: '', type: 'success' });
    }, 3000);
  };

  useEffect(() => {
    async function fetchUserData() {
      if (currentUser) {
        setEmail(currentUser.email || '');
        try {
          const profile = await api.get('/me');
          const fetchedName = profile.name || currentUser.displayName || '';
          setRoleName(profile.role_name || '');

          setName(fetchedName);
          setInitialName(fetchedName);

        } catch (err) {
          console.error("Gagal memuat profil:", err);
          setError("Gagal mengambil data pengguna dari database.");
        } finally {
          setFetching(false);
        }
      }
    }

    fetchUserData();
  }, [currentUser]);

  const handleCancelClick = () => {
    setConfirmModal({
      show: true,
      type: 'cancel',
      message: 'Apakah anda yakin membatalkan perubahan?',
      action: () => {
        setName(initialName);
        setIsEditing(false);
        setIsChangingPassword(false);
        setCurrentPassword('');
        setNewPassword('');
        setConfirmPassword('');
        setError('');
        setConfirmModal({ show: false, type: '', action: null });
      }
    });
  };

  const handleSaveClick = (e) => {
    e.preventDefault();
    setConfirmModal({
      show: true,
      type: 'save',
      message: 'Apakah anda yakin melakukan perubahan?',
      action: () => {
        setConfirmModal({ show: false, type: '', action: null });
        executeSave();
      }
    });
  };

  const executeSave = async () => {
    setError('');
    setLoading(true);

    try {
      // Hanya nama yang dikirim; role tidak dapat diubah dari profil sendiri.
      await api.put('/me', { name });

      if (isChangingPassword) {
        if (!currentPassword) {
          throw new Error('Current Password wajib diisi.');
        }
        if (newPassword !== confirmPassword) {
          throw new Error('New Password dan Confirm New Password tidak cocok.');
        }
        if (newPassword.length < 6) {
          throw new Error('Password baru minimal harus terdiri dari 6 karakter.');
        }

        const credential = EmailAuthProvider.credential(currentUser.email, currentPassword);
        await reauthenticateWithCredential(currentUser, credential);
        await updatePassword(currentUser, newPassword);

        setCurrentPassword('');
        setNewPassword('');
        setConfirmPassword('');
        setIsChangingPassword(false);
      }

      setInitialName(name);
      setIsEditing(false);
      showToast('Profile & access updated successfully', 'success');
    } catch (err) {
      console.error("Gagal menyimpan perubahan:", err);
      setError(err.message || 'Gagal menyimpan perubahan.');
    } finally {
      setLoading(false);
    }
  };

  if (fetching) {
    return (
      <div style={{ background: '#ffffff', padding: '30px', borderRadius: '8px', maxWidth: '700px', margin: '0 auto', textAlign: 'center' }}>
        <p style={{ color: '#666' }}>Memuat informasi akun...</p>
      </div>
    );
  }

  return (
    <div style={{ position: 'relative', background: '#ffffff', padding: '30px', borderRadius: '8px', maxWidth: '750px', margin: '0 auto', boxShadow: '0 2px 4px rgba(0,0,0,0.05)' }}>
      
      {/* Toast Notification Modern */}
      {toast.show && (
        <div style={{
          position: 'fixed', top: '20px', right: '20px', background: '#ffffff', border: '1px solid #e0e0e0',
          boxShadow: '0 4px 12px rgba(0,0,0,0.15)', borderRadius: '6px', padding: '12px 20px', display: 'flex',
          alignItems: 'center', gap: '12px', zIndex: 9999
        }}>
          <div style={{ width: '22px', height: '22px', borderRadius: '50%', background: '#28a745', color: '#fff', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: '12px', fontWeight: 'bold' }}>✓</div>
          <div>
            <div style={{ fontSize: '13px', fontWeight: 'bold', color: '#333' }}>Success</div>
            <div style={{ fontSize: '12px', color: '#666' }}>{toast.message}</div>
          </div>
        </div>
      )}

      {/* Modal Konfirmasi Kustom */}
      {confirmModal.show && (
        <div style={{
          position: 'fixed', top: 0, left: 0, width: '100vw', height: '100vh', background: 'rgba(0,0,0,0.4)',
          display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 9998
        }}>
          <div style={{ background: '#ffffff', padding: '25px', borderRadius: '8px', width: '380px', boxShadow: '0 4px 20px rgba(0,0,0,0.2)', textAlign: 'center' }}>
            <h3 style={{ margin: '0 0 10px 0', fontSize: '18px', color: '#333' }}>Konfirmasi</h3>
            <p style={{ color: '#666', fontSize: '14px', marginBottom: '20px' }}>{confirmModal.message}</p>
            <div style={{ display: 'flex', justifyContent: 'center', gap: '10px' }}>
              <button 
                onClick={() => setConfirmModal({ show: false, type: '', action: null })}
                style={{ padding: '8px 16px', background: '#e9ecef', color: '#333', border: 'none', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' }}
              >
                Tidak
              </button>
              <button 
                onClick={confirmModal.action}
                style={{ padding: '8px 16px', background: '#007bff', color: '#fff', border: 'none', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' }}
              >
                Ya, Lanjutkan
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Header dengan Tombol Edit / Cancel */}
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '20px', borderBottom: '1px solid #eee', paddingBottom: '12px' }}>
        <h2 style={{ color: '#333', fontSize: '20px', margin: 0 }}>
          Account Information
        </h2>
        <button
          type="button"
          onClick={() => {
            if (isEditing) {
              handleCancelClick();
            } else {
              setIsEditing(true);
            }
          }}
          style={{
            padding: '8px 16px',
            background: isEditing ? '#6c757d' : '#ffc107',
            color: isEditing ? '#fff' : '#000',
            border: 'none',
            borderRadius: '4px',
            fontWeight: 'bold',
            cursor: 'pointer',
            fontSize: '13px'
          }}
        >
          {isEditing ? 'Cancel' : '✏️ Edit Profile'}
        </button>
      </div>

      {error && <div style={{ padding: '10px 15px', background: '#f8d7da', color: '#721c24', borderRadius: '4px', marginBottom: '15px', fontSize: '14px' }}>{error}</div>}

      <form onSubmit={handleSaveClick}>
        <div style={{ display: 'flex', alignItems: 'center', marginBottom: '20px' }}>
          <label style={{ width: '150px', fontSize: '13px', fontWeight: 'bold', color: '#333' }}>
            Email <span style={{ color: 'red' }}>*</span>
          </label>
          <input 
            type="email" 
            value={email} 
            disabled 
            style={{ flex: 1, padding: '10px', background: '#f1f3f5', border: '1px solid #ced4da', borderRadius: '4px', color: '#6c757d', cursor: 'not-allowed' }} 
          />
        </div>

        <div style={{ display: 'flex', alignItems: 'center', marginBottom: '20px' }}>
          <label style={{ width: '150px', fontSize: '13px', fontWeight: 'bold', color: '#333' }}>
            Role / Jabatan
          </label>
          <input 
            type="text" 
            value={roleName} 
            disabled 
            style={{ flex: 1, padding: '10px', background: '#f1f3f5', border: '1px solid #ced4da', borderRadius: '4px', color: '#495057', fontWeight: 'bold', cursor: 'not-allowed' }} 
          />
        </div>

        <div style={{ display: 'flex', alignItems: 'center', marginBottom: '20px' }}>
          <label style={{ width: '150px', fontSize: '13px', fontWeight: 'bold', color: '#333' }}>
            Nama Lengkap <span style={{ color: 'red' }}>*</span>
          </label>
          <input 
            type="text" 
            value={name} 
            onChange={(e) => setName(e.target.value)} 
            disabled={!isEditing}
            required 
            style={{ 
              flex: 1, 
              padding: '10px', 
              border: '1px solid #ccc', 
              borderRadius: '4px', 
              background: isEditing ? '#fff' : '#f1f3f5',
              cursor: isEditing ? 'text' : 'not-allowed',
              color: '#333'
            }} 
          />
        </div>

        <div style={{ display: 'flex', alignItems: 'center', marginBottom: '20px' }}>
          <label style={{ width: '150px', fontSize: '13px', fontWeight: 'bold', color: '#333' }}>
            Password <span style={{ color: 'red' }}>*</span>
          </label>
          <div style={{ flex: 1, display: 'flex', gap: '10px', alignItems: 'center' }}>
            <input 
              type="password" 
              value="••••••••••••" 
              disabled 
              style={{ flex: 1, padding: '10px', background: '#f1f3f5', border: '1px solid #ced4da', borderRadius: '4px', color: '#6c757d', cursor: 'not-allowed' }} 
            />
            <button 
              type="button"
              disabled={!isEditing}
              onClick={() => setIsChangingPassword(!isChangingPassword)}
              style={{ 
                padding: '10px 15px', 
                background: isEditing ? '#e9ecef' : '#e2e6ea', 
                color: isEditing ? '#333' : '#6c757d', 
                border: '1px solid #ced4da', 
                borderRadius: '4px', 
                cursor: isEditing ? 'pointer' : 'not-allowed', 
                fontWeight: '500', 
                fontSize: '13px', 
                whiteSpace: 'nowrap' 
              }}
            >
              {isChangingPassword ? 'Cancel Password' : 'Change Password'}
            </button>
          </div>
        </div>

        {/* Form Ubah Password */}
        {isEditing && isChangingPassword && (
          <div style={{ background: '#f8f9fa', padding: '20px', borderRadius: '6px', border: '1px solid #e9ecef', marginBottom: '20px' }}>
            <h4 style={{ margin: '0 0 15px 0', fontSize: '15px', color: '#333' }}>Ubah Password Akun</h4>

            <div style={{ marginBottom: '15px' }}>
              <label style={{ display: 'block', fontSize: '12px', fontWeight: 'bold', marginBottom: '5px', color: '#333' }}>Current Password *</label>
              <div style={{ position: 'relative', display: 'flex', alignItems: 'center' }}>
                <input 
                  type={showCurrentPassword ? 'text' : 'password'} 
                  value={currentPassword} 
                  onChange={(e) => setCurrentPassword(e.target.value)} 
                  placeholder="Please input current password" 
                  style={{ 
                    width: '100%', 
                    padding: '9px 40px 9px 9px', 
                    border: '1px solid #ccc', 
                    borderRadius: '4px', 
                    backgroundColor: '#ffffff', 
                    color: '#333333', 
                    boxSizing: 'border-box' 
                  }} 
                />
                <button
                  type="button"
                  onClick={() => setShowCurrentPassword(!showCurrentPassword)}
                  style={{ position: 'absolute', right: '10px', background: 'none', border: 'none', cursor: 'pointer', fontSize: '16px' }}
                  title={showCurrentPassword ? 'Sembunyikan password' : 'Tampilkan password'}
                >
                  {showCurrentPassword ? '👁️' : '👁️‍🗨️'}
                </button>
              </div>
            </div>

            <div style={{ marginBottom: '15px' }}>
              <label style={{ display: 'block', fontSize: '12px', fontWeight: 'bold', marginBottom: '5px', color: '#333' }}>New Password *</label>
              <div style={{ position: 'relative', display: 'flex', alignItems: 'center' }}>
                <input 
                  type={showNewPassword ? 'text' : 'password'} 
                  value={newPassword} 
                  onChange={(e) => setNewPassword(e.target.value)} 
                  placeholder="Please input new password" 
                  style={{ 
                    width: '100%', 
                    padding: '9px 40px 9px 9px', 
                    border: '1px solid #ccc', 
                    borderRadius: '4px', 
                    backgroundColor: '#ffffff', 
                    color: '#333333', 
                    boxSizing: 'border-box' 
                  }} 
                />
                <button
                  type="button"
                  onClick={() => setShowNewPassword(!showNewPassword)}
                  style={{ position: 'absolute', right: '10px', background: 'none', border: 'none', cursor: 'pointer', fontSize: '16px' }}
                  title={showNewPassword ? 'Sembunyikan password' : 'Tampilkan password'}
                >
                  {showNewPassword ? '👁️' : '👁️‍🗨️'}
                </button>
              </div>
            </div>

            <div>
              <label style={{ display: 'block', fontSize: '12px', fontWeight: 'bold', marginBottom: '5px', color: '#333' }}>Confirm New Password *</label>
              <div style={{ position: 'relative', display: 'flex', alignItems: 'center' }}>
                <input 
                  type={showConfirmPassword ? 'text' : 'password'} 
                  value={confirmPassword} 
                  onChange={(e) => setConfirmPassword(e.target.value)} 
                  placeholder="Please input new password again" 
                  style={{ 
                    width: '100%', 
                    padding: '9px 40px 9px 9px', 
                    border: '1px solid #ccc', 
                    borderRadius: '4px', 
                    backgroundColor: '#ffffff', 
                    color: '#333333', 
                    boxSizing: 'border-box' 
                  }} 
                />
                <button
                  type="button"
                  onClick={() => setShowConfirmPassword(!showConfirmPassword)}
                  style={{ position: 'absolute', right: '10px', background: 'none', border: 'none', cursor: 'pointer', fontSize: '16px' }}
                  title={showConfirmPassword ? 'Sembunyikan password' : 'Tampilkan password'}
                >
                  {showConfirmPassword ? '👁️' : '👁️‍🗨️'}
                </button>
              </div>
            </div>
          </div>
        )}

        {isEditing && (
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: '30px', borderTop: '1px solid #eee', paddingTop: '20px' }}>
            <button 
              type="submit" 
              disabled={loading}
              style={{ padding: '10px 25px', background: '#007bff', color: '#fff', border: 'none', borderRadius: '4px', fontWeight: 'bold', cursor: 'pointer', fontSize: '14px' }}
            >
              {loading ? 'Saving...' : 'Save Changes'}
            </button>
          </div>
        )}
      </form>
    </div>
  );
}