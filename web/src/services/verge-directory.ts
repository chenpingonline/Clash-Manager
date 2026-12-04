import { parse } from 'yaml'

export type VergeDirectory = { index: string; files: Record<string, string> }

// Directory pickers provide a browser-relative path. Upload the index and the
// files it references, leaving preferences, logs and unused files on disk.
export async function readVergeDirectory(selection: FileList | readonly File[]): Promise<VergeDirectory> {
  const files = Array.from(selection)
  const indexes = files.filter(file => /^[^/]+\/profiles\.yaml$/.test(file.webkitRelativePath))
  const indexFile = indexes[0]
  if (indexes.length !== 1 || !indexFile) throw new Error('请选择包含 profiles.yaml 的 Verge 配置目录')

  const index = await indexFile.text()
  let items: unknown
  try {
    const document: unknown = parse(index)
    items = document && typeof document === 'object' && 'items' in document ? document.items : undefined
  } catch {
    throw new Error('profiles.yaml 不是支持的 Verge 目录索引')
  }
  if (!Array.isArray(items)) throw new Error('profiles.yaml 不是支持的 Verge 目录索引')

  const paths = new Set<string>()
  for (const item of items) {
    const file = item?.file
    if (typeof file === 'string' && !/[\\:\0]/.test(file) &&
        file.split('/').every(part => part !== '' && part !== '.' && part !== '..')) {
      paths.add(`profiles/${file}`)
    }
  }

  const prefix = indexFile.webkitRelativePath.slice(0, -'profiles.yaml'.length)
  const matches = files
    .filter(file => file.webkitRelativePath.startsWith(prefix))
    .map(file => ({ file, path: file.webkitRelativePath.slice(prefix.length) }))
    .filter(({ path }) => paths.has(path))
  const size = indexFile.size + matches.reduce((total, { file }) => total + file.size, 0)
  if (size > 12 * 1024 * 1024) throw new Error('迁移目录中的引用文件超过 12 MiB')

  const contents = await Promise.all(matches.map(async ({ file, path }) => [path, await file.text()] as const))
  return { index, files: Object.fromEntries(contents) }
}
