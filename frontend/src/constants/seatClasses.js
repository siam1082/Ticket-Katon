export const SEAT_CLASS_OPTIONS = {
  bus: [
    { value: 'AC', label: 'AC' },
    { value: 'NON_AC', label: 'Non-AC' },
  ],
  train: [
    { value: 'AC', label: 'AC (Snigdha / AC)' },
    { value: 'SHOVON', label: 'Shovon' },
    { value: 'CABIN', label: 'Cabin' },
  ],
  launch: [
    { value: 'STANDARD', label: 'Standard deck' },
    { value: 'CABIN', label: 'Cabin' },
    { value: 'AC_CABIN', label: 'AC Cabin' },
  ],
};

export function seatClassMatches(transportType, storedClass, filter) {
  if (!filter) return true;
  const type = String(transportType || '').toUpperCase();
  const value = String(storedClass || '').toUpperCase().replaceAll('-', '_');
  switch (type) {
    case 'BUS':
      return filter === 'AC'
        ? value === 'AC' || value.startsWith('AC_')
        : filter === 'NON_AC' && (value.startsWith('NON_AC_') || value === 'NON_AC');
    case 'TRAIN':
      if (filter === 'AC') return value === 'SNIGDHA' || value === 'AC' || value.startsWith('AC_');
      if (filter === 'SHOVON') return value === 'SHOVON' || value === 'SHOVON_CHAIR';
      return filter === 'CABIN' && value.includes('CABIN');
    case 'LAUNCH':
      if (filter === 'STANDARD') return ['DECK', 'DECK_CHAIR', 'STANDARD'].includes(value);
      if (filter === 'AC_CABIN') return value.startsWith('AC_CABIN') || value.startsWith('CABIN_AC');
      return filter === 'CABIN' && value.includes('CABIN') && !value.startsWith('AC_CABIN') && !value.startsWith('CABIN_AC');
    default:
      return false;
  }
}
