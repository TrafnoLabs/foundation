import { Actions, DockLocation, type Model } from 'flexlayout-react'
import { opens } from '../../logging/vitals.ts'
import { extensions } from '../../workbench/extensions/index.ts'
import { editors, type EditableObject } from '../../workbench/points.ts'

export type { EditableObject } from '../../workbench/points.ts'

// The tab an object is edited in
export function tabIdOf(object: EditableObject): string {
  return `${object.kind}:${object.id}`
}

export class EditorRegistry {
  private model: Model

  constructor(model: Model) {
    this.model = model
  }

  // The model now shown: a workspace switch or another window's layout
  // replaces it (forge 16b); the registry handed to editors stays the same
  setModel(model: Model) {
    this.model = model
  }

  // Focuses the object's editor tab if one is open, otherwise opens a new
  // one. The tab shows the workbench.editor contribution of the object's
  // kind, or a placeholder when there is none.
  edit(object: EditableObject) {
    const tabId = tabIdOf(object)
    if (this.model.getNodeById(tabId)) {
      this.model.doAction(Actions.selectTab(tabId))
      return
    }

    const tabset = this.model.getActiveTabset() ?? this.model.getFirstTabSet()
    if (!tabset) return

    opens(tabId)
    const editorName = extensions.get(editors).find((c) => c.id === object.kind)?.name ?? object.kind
    this.model.doAction(
      Actions.addNode(
        {
          type: 'tab',
          id: tabId,
          name: object.name ?? `${editorName} ${object.id}`,
          helpText: object.helpText,
          component: object.kind,
          config: { object },
        },
        tabset.getId(),
        DockLocation.CENTER,
        -1,
        true,
      ),
    )
  }

  // Opens the object as edit does, but an open tab shows it afresh, for a
  // link to a place inside it. The tab keeps its place: closing it and
  // adding one of the same id at once would leave it blank (forge
  // 099-031), since the layout keeps the closed tab's content for the id.
  reopen(object: EditableObject) {
    const tabId = tabIdOf(object)
    if (this.model.getNodeById(tabId)) this.model.doAction(Actions.updateNodeAttributes(tabId, { config: { object } }))
    this.edit(object)
  }

  // Shows a changed object in its open tab, under its new name, without
  // focusing it: a file that was renamed (forge 89n)
  update(object: EditableObject) {
    const tabId = tabIdOf(object)
    if (!this.model.getNodeById(tabId)) return
    this.model.doAction(Actions.updateNodeAttributes(tabId, { config: { object }, helpText: object.helpText }))
    if (object.name) this.model.doAction(Actions.renameTab(tabId, object.name))
  }

  // Focuses an open editor tab; false when there is no such tab
  focus(tabId: string): boolean {
    if (!this.model.getNodeById(tabId)) return false
    this.model.doAction(Actions.selectTab(tabId))
    return true
  }

  // Whether an editor tab is open
  isOpen(tabId: string): boolean {
    return !!this.model.getNodeById(tabId)
  }

  // Renames an open editor tab, e.g. after its object is renamed
  rename(tabId: string, name: string) {
    if (this.model.getNodeById(tabId)) this.model.doAction(Actions.renameTab(tabId, name))
  }

  // Closes an editor tab, e.g. after its object is deleted
  close(tabId: string) {
    if (this.model.getNodeById(tabId)) this.model.doAction(Actions.deleteTab(tabId))
  }
}
