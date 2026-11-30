import { NavLink, Outlet } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { api } from '../api'
import { EnvSelect, useEnv } from './ui'

export function Layout() {
  const { environments, envKey } = useEnv()
  const { data: meta } = useQuery({ queryKey: ['meta'], queryFn: api.meta })
  const pending = environments.reduce((n, e) => n + e.pendingCount, 0)
  const current = environments.find((e) => e.key === envKey)

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">⚑</div>
          Switchboard
        </div>
        <NavLink to="/flags" className="nav-link">Flags</NavLink>
        <NavLink to="/deploy" className="nav-link">
          Deployments
          {pending > 0 && <span className="count">{pending}</span>}
        </NavLink>
        <NavLink to="/segments" className="nav-link">Segments</NavLink>
        <NavLink to="/insights" className="nav-link">Insights</NavLink>
        <div className="nav-section">Admin</div>
        <NavLink to="/audit" className="nav-link">Audit log</NavLink>
        <NavLink to="/settings" className="nav-link">Settings</NavLink>
        <div className="sidebar-footer">
          Signed in as <b style={{ color: '#c3c9d3' }}>{meta?.actor ?? '…'}</b>
          <br />
          Serving through GO Feature Flag
        </div>
      </aside>
      <div className="main">
        <div className="topbar">
          <span className="faint small">Environment</span>
          <EnvSelect />
          {current && (
            <span className="small muted row" style={{ gap: 6 }}>
              {current.latestDeployment ? (
                <>
                  <span className={`dot ${current.latestDeployment.status === 'confirmed' ? 'dot-ok' : 'dot-warn'}`} />
                  v{current.latestDeployment.version}{' '}
                  {current.latestDeployment.status === 'confirmed' ? 'live' : 'waiting for relay proxy'}
                </>
              ) : (
                <>
                  <span className="dot" /> never deployed
                </>
              )}
              {current.pendingCount > 0 && (
                <NavLink to={`/deploy/${current.key}`} className="badge badge-warn">
                  {current.pendingCount} pending
                </NavLink>
              )}
            </span>
          )}
        </div>
        <div className="content">
          <Outlet />
        </div>
      </div>
    </div>
  )
}
