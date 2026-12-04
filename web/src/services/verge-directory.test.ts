import { describe, expect, it } from 'vitest'
import { readVergeDirectory } from './verge-directory'

function file(path: string, content: string) {
  const value = new File([content], path.slice(path.lastIndexOf('/') + 1))
  Object.defineProperty(value, 'webkitRelativePath', { value: path })
  return value
}

describe('Verge directory selection', () => {
  it('uploads profile references and skips other files from the selected directory', async () => {
    const index = 'items: [{file: Script.js}, {file: remote.yaml}, {file: ../verge.yaml}]'
    const directory = await readVergeDirectory([
      file('verge/profiles.yaml', index),
      file('verge/profiles/Script.js', 'function main(config) { return config }'),
      file('verge/profiles/remote.yaml', 'rules: []'),
      file('verge/profiles/unreferenced.yaml', 'private'),
      file('verge/verge.yaml', 'private'),
    ])
    expect(directory).toEqual({
      index,
      files: {
        'profiles/Script.js': 'function main(config) { return config }',
        'profiles/remote.yaml': 'rules: []',
      },
    })
  })

  it('rejects the profiles subfolder and standalone subscription YAML', async () => {
    await expect(readVergeDirectory([file('profiles/Script.js', 'script')])).rejects.toThrow('profiles.yaml')
    await expect(readVergeDirectory([file('verge/profiles.yaml', 'rules: []')])).rejects.toThrow('Verge')
  })
})
