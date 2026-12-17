import { describe, expect, it } from 'vitest'
import { ME, requesterChangeBody, reporterFields, type Requester } from './requester'

describe('reporterFields', () => {
  const ada = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }

  const cases: { name: string; who: Requester; want: unknown }[] = [
    { name: 'me sends nothing', who: ME, want: { fields: {} } },
    {
      name: 'a picked user sends their id and nothing else',
      who: { mode: 'user', picked: ada },
      want: { fields: { reporter_user_id: 'u-ada' } },
    },
    {
      name: 'another user with nobody picked cannot be sent',
      who: { mode: 'user', picked: null },
      want: { error: 'Pick a requester from the search results, or choose Me.' },
    },
    {
      name: 'an address, a name and no phone are trimmed and the phone is left out',
      who: { mode: 'email', email: '  new.person@example.com ', name: ' Ada ', phone: '  ' },
      want: { fields: { reporter_email: 'new.person@example.com', guest_name: 'Ada' } },
    },
    {
      name: 'a phone number is sent when given',
      who: { mode: 'email', email: 'new.person@example.com', name: 'Ada', phone: ' 555-0100 ' },
      want: { fields: { reporter_email: 'new.person@example.com', guest_name: 'Ada', guest_phone: '555-0100' } },
    },
    {
      name: 'a blank address cannot be sent',
      who: { mode: 'email', email: '   ', name: 'Ada', phone: '' },
      want: { error: "Type the requester's email address, or choose Me." },
    },
    {
      name: 'an address without a name cannot be sent',
      who: { mode: 'email', email: 'new.person@example.com', name: '  ', phone: '' },
      want: { error: "Type the requester's name, or choose Me." },
    },
  ]

  it.each(cases)('$name', ({ who, want }) => {
    expect(reporterFields(who)).toEqual(want)
  })
})

describe('requesterChangeBody (#857)', () => {
  const ada = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }

  // A change always says who: Me is the caller's own id, never "no field".
  const cases: { name: string; who: Requester; want: unknown }[] = [
    { name: 'Me sends the caller id explicitly', who: ME, want: { body: { reporter_user_id: 'u-me' } } },
    {
      name: 'a picked user sends their id',
      who: { mode: 'user', picked: ada },
      want: { body: { reporter_user_id: 'u-ada' } },
    },
    {
      name: 'another user with nobody picked is refused',
      who: { mode: 'user', picked: null },
      want: { error: 'Pick a requester from the search results, or choose Me.' },
    },
    {
      name: 'an address and a name send the change shape, with no phone when blank',
      who: { mode: 'email', email: ' new.person@example.com ', name: ' Ada ', phone: ' ' },
      want: { body: { reporter_email: 'new.person@example.com', guest_name: 'Ada' } },
    },
    {
      name: 'a phone number is sent when given',
      who: { mode: 'email', email: 'new.person@example.com', name: 'Ada', phone: '555-0100' },
      want: { body: { reporter_email: 'new.person@example.com', guest_name: 'Ada', guest_phone: '555-0100' } },
    },
    {
      name: 'an address with no name is refused',
      who: { mode: 'email', email: 'new.person@example.com', name: ' ', phone: '' },
      want: { error: "Type the requester's name, or choose Me." },
    },
  ]

  it.each(cases)('$name', ({ who, want }) => {
    expect(requesterChangeBody(who, 'u-me')).toEqual(want)
  })
})
