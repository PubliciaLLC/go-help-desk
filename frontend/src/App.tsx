import { useSyncExternalStore } from 'react'
import { RouterProvider } from '@tanstack/react-router'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { router } from './router'
import { ThemeController } from './components/theme/ThemeController'
import { ReauthDialog } from './components/ReauthDialog'
import { MaintenanceScreen } from './components/MaintenanceScreen'
import { holdsToken, maintenance } from './lib/maintenance'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      staleTime: 30_000,
    },
  },
})

export default function App() {
  // #873: while the server waits for a secrets rotation, nothing else is shown.
  // A page that holds a one-time token in memory keeps it (lib/maintenance.ts).
  const inMaintenance = useSyncExternalStore(maintenance.subscribe, maintenance.isActive) && !holdsToken()
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeController />
      {inMaintenance ? <MaintenanceScreen /> : <RouterProvider router={router} />}
      {/* Once, at the root: the API client opens it from anywhere (lib/reauth.ts). */}
      <ReauthDialog />
    </QueryClientProvider>
  )
}
