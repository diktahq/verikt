//! Walking a syntax tree.

use tree_sitter::Node;

/// Calls `see` for `root` and the nodes below it, and leaves out what lies below a
/// node for which it returns false.
///
/// It keeps no call stack. A function that called itself for each level ran out of
/// it on one long expression in a bundled file, and the whole check stopped.
pub(crate) fn visit<'t>(root: Node<'t>, mut see: impl FnMut(Node<'t>) -> bool) {
    let mut cursor = root.walk();
    loop {
        if see(cursor.node()) && cursor.goto_first_child() {
            continue;
        }
        while !cursor.goto_next_sibling() {
            if !cursor.goto_parent() {
                return;
            }
        }
    }
}
