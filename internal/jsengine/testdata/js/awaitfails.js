// Test module whose top-level await fails.
await null;
throw new RangeError('the top-level await failed');
