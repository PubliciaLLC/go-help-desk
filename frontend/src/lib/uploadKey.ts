// The key of a file in an upload list's states. Position as well as name: two
// files may share a name, and a name alone would show one file's result on both.
export const uploadKey = (file: File, index: number) => `${index}:${file.name}`
