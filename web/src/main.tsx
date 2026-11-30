import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import './index.css'
import { Layout } from './components/Layout'
import { EnvProvider } from './components/ui'
import { FlagsPage } from './pages/FlagsPage'
import { FlagPage } from './pages/FlagPage'
import { DeployPage } from './pages/DeployPage'
import { SegmentsPage } from './pages/SegmentsPage'
import { InsightsPage } from './pages/InsightsPage'
import { AuditPage } from './pages/AuditPage'
import { SettingsPage } from './pages/SettingsPage'

const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 5_000, refetchOnWindowFocus: true, retry: 1 } },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <EnvProvider>
          <Routes>
            <Route element={<Layout />}>
              <Route index element={<Navigate to="/flags" replace />} />
              <Route path="flags" element={<FlagsPage />} />
              <Route path="flags/:key" element={<FlagPage />} />
              <Route path="flags/:key/:tab" element={<FlagPage />} />
              <Route path="deploy" element={<DeployPage />} />
              <Route path="deploy/:env" element={<DeployPage />} />
              <Route path="segments" element={<SegmentsPage />} />
              <Route path="insights" element={<InsightsPage />} />
              <Route path="audit" element={<AuditPage />} />
              <Route path="settings" element={<SettingsPage />} />
              <Route path="*" element={<Navigate to="/flags" replace />} />
            </Route>
          </Routes>
        </EnvProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
