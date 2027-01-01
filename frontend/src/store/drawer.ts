import { create } from 'zustand'

// Whether the phone navigation drawer is open. It lives outside Layout because
// every page renders its own Layout: while the next page is loading, the old
// one is still on screen and its menu button still works, and a drawer opened
// then has to survive the swap. The router closes it when a navigation starts.
interface DrawerState {
  open: boolean
  setOpen: (open: boolean) => void
}

export const useDrawerStore = create<DrawerState>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))
