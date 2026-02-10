import { FiLogOut, FiUser } from 'react-icons/fi';
import type { User } from '../api';
import logoSvg from '../assets/logo.svg';

interface HeaderProps {
  user?: User;
}

export function Header({ user }: HeaderProps) {
  const handleLogout = async () => {
    try {
      await fetch('/auth/logout', { method: 'POST' });
      window.location.href = '/';
    } catch (error) {
      console.error('Logout failed:', error);
    }
  };

  return (
    <header className="header">
      <div className="header-brand">
        <img src={logoSvg} alt="Geal AI" style={{ width: 28, height: 28, marginRight: 8 }} />
        <h1><span style={{ color: '#f5b041' }}>Geal</span> Knowledge</h1>
      </div>
      <div className="header-user">
        {user ? (
          <>
            {user.picture_url ? (
              <img src={user.picture_url} alt={user.name} className="avatar" />
            ) : (
              <FiUser className="avatar-icon" />
            )}
            <span className="user-name">{user.name}</span>
            <button onClick={handleLogout} className="btn btn-sm">
              <FiLogOut /> Logout
            </button>
          </>
        ) : (
          <a href="/auth/google" className="btn btn-primary">
            Sign in with Google
          </a>
        )}
      </div>
    </header>
  );
}
