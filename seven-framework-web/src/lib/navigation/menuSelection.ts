// Checking an operation includes its ancestors, never adjacent operations.
// Unchecking a directory drops that subtree, preserving unrelated grants.
export function selectMenu(
  tree: API.MenuVO[],
  current: string[],
  key: string,
  checked: boolean,
): string[] {
  const next = new Set(current);
  function remove(node: API.MenuVO) {
    next.delete(String(node.id));
    node.children?.forEach(remove);
  }
  function visit(node: API.MenuVO): boolean {
    const id = String(node.id);
    if (id === key) {
      if (checked) next.add(id);
      else remove(node);
      return true;
    }
    if (!node.children?.some(visit)) return false;
    if (checked) next.add(id);
    return true;
  }
  tree.some(visit);
  return [...next];
}

// Preserve the path to each result and keep a matching page's operations together.
export function matchingMenus(tree: API.MenuVO[], query: string): API.MenuVO[] {
  const term = query.trim().toLowerCase();
  if (!term) return tree;
  return tree.flatMap((node) => {
    if ([node.name, node.path, node.permission].some((value) => value?.toLowerCase().includes(term))) {
      return [node];
    }
    const children = matchingMenus(node.children ?? [], term);
    return children.length ? [{ ...node, children }] : [];
  });
}
