import React, { useState } from 'react';
// Pastikan signInWithEmailAndPassword sudah diimpor di sini:
import { signInWithEmailAndPassword } from 'firebase/auth';
import { auth } from '../firebase';
import { api } from '../api';

export default function Login({ onLoginSuccess }) {
  const [isRegistering, setIsRegistering] = useState(false);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e) => {
    e.preventDefault();
    setLoading(true);
    setError('');
    setNotice('');

    try {
      if (isRegistering) {
        // Akun Auth + profil Firestore dibuat oleh backend (role ditentukan server).
        const res = await api.post('/auth/register', { name, email, password }, { authenticated: false });
        if (res && res.status === 'pending') {
          // Pendaftar mandiri harus disetujui Super Admin dulu; jangan langsung login.
          setNotice('Pendaftaran berhasil. Akun Anda menunggu persetujuan Super Admin. Anda dapat login setelah akun disetujui.');
          setIsRegistering(false);
          setPassword('');
          return;
        }
        await signInWithEmailAndPassword(auth, email, password);
        alert('Pendaftaran berhasil!');
      } else {
        // Proses Login yang sebelumnya error karena belum diimpor
        await signInWithEmailAndPassword(auth, email, password);
      }
      onLoginSuccess();
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  return (
    <div style={styles.container}>
      <form onSubmit={handleSubmit} style={styles.form}>
        <h2 style={{ color: '#000000' }}>{isRegistering ? 'Form Pendaftaran User' : 'Login SIntara ERP'}</h2>
        {error && <p style={styles.error}>{error}</p>}
        {notice && <p style={styles.notice} data-testid="register-notice">{notice}</p>}

        {isRegistering && (
          <div style={styles.inputGroup}>
            <label>Nama:</label>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              style={styles.input}
            />
          </div>
        )}

        <div style={styles.inputGroup}>
          <label style={{ color: '#000000' }}>Email:</label>
          <input
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            required
            style={{ ...styles.input, color: '#000000' }}
          />
        </div>

        <div style={styles.inputGroup}>
          <label style={{ color: '#000000' }}>Password:</label>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            style={{ ...styles.input, color: '#000000' }}
          />
        </div>
        <button type="submit" disabled={loading} style={styles.button}>
          {loading ? 'Memproses...' : (isRegistering ? 'Daftar' : 'Login')}
        </button>

        <p style={styles.switchText} onClick={() => setIsRegistering(!isRegistering)}>
          {isRegistering ? 'Sudah punya akun? Login' : 'Belum punya akun? Daftar'}
        </p>
      </form>
    </div>
  );
}

const styles = {
  container: { display: 'flex', justifyContent: 'center', alignItems: 'center', minHeight: '100vh', backgroundColor: '#f4f6f9' },
  form: { background: 'white', padding: '30px', borderRadius: '8px', boxShadow: '0 4px 12px rgba(0,0,0,0.1)', width: '350px' },
  inputGroup: { marginBottom: '15px', display: 'flex', flexDirection: 'column' },
  input: { padding: '8px', marginTop: '5px', borderRadius: '4px', border: '1px solid #ccc' },
  button: { width: '100%', padding: '10px', backgroundColor: '#007bff', color: 'white', border: 'none', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' },
  error: { color: 'red', fontSize: '13px', marginBottom: '10px' },
  notice: { color: '#155724', background: '#d4edda', padding: '8px 10px', borderRadius: '4px', fontSize: '13px', marginBottom: '10px' },
  switchText: { marginTop: '15px', textAlign: 'center', color: '#007bff', cursor: 'pointer', fontSize: '14px' }
};