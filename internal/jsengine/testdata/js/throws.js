// Test module whose top level throws.
export const a = 1;
throw new TypeError('the module throws at its top level');
