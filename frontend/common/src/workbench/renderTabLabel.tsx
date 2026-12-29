import { BorderNode, type ITabRenderValues, type TabNode } from 'flexlayout-react'
import TabLabel from './TabLabel.tsx'

// A Layout's onRenderTab. A border's tabs, whose names are Axiom's own and
// short, are left as they are.
export function renderTabLabel(node: TabNode, values: ITabRenderValues) {
  if (node.getParent() instanceof BorderNode) return
  values.content = <TabLabel name={node.getName()} help={node.getHelpText()} />
}
