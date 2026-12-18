import { RouterProvider } from '@tanstack/react-router'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { router } from './router'
import { ThemeController } from './components/theme/ThemeController'
import { ReauthDialog } from './components/ReauthDialog'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      staleTime: 30_000,
    },
  },
})

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeController />
      <RouterProvider router={router} />
      {/* Once, at the root: the API client opens it from anywhere (lib/reauth.ts). */}
      <ReauthDialog />
    </QueryClientProvider>
  )
}
