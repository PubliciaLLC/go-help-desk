import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import type { FieldType } from '@/api/types'

interface CustomFieldInputProps {
  id: string
  type: FieldType
  options?: string[]
  maxLength?: number
  value: string
  onChange: (value: string) => void
  disabled?: boolean
}

// One custom field on the new-ticket and guest forms. The ticket page's card has
// its own: it also shows a value whose option was retired since.
export function CustomFieldInput({ id, type, options, maxLength, value, onChange, disabled }: CustomFieldInputProps) {
  const shared = {
    id, value, disabled,
    onChange: (e: { target: { value: string } }) => onChange(e.target.value),
  }
  switch (type) {
    case 'textarea':
      return <Textarea {...shared} rows={3} maxLength={maxLength} />
    case 'number':
      return <Input {...shared} type="number" />
    case 'select':
      return (
        <Select {...shared}>
          <option value="">Select…</option>
          {(options ?? []).map((opt) => (
            <option key={opt} value={opt}>{opt}</option>
          ))}
        </Select>
      )
    default:
      return <Input {...shared} maxLength={maxLength} />
  }
}
