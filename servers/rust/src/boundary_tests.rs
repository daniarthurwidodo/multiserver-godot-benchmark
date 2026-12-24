//! The module boundary check (AC21). It reads the source files and fails when a module uses a forbidden module.
//! Rust cannot enforce this inside one crate, so the test parses `crate::<module>` paths.

use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};

// Shared base: every module can use these.
const SHARED_MODULES: [&str; 3] = ["protocol", "applog", "metrics"];

// Each module can use only the modules in its list, plus the shared base and itself.
// `match` is a Rust keyword, so the match module is `match_`.
const ALLOWED_MODULES: [(&str, &[&str]); 11] = [
    ("main", &["app", "cli"]),
    ("cli", &["app"]),
    ("app", &["transport", "session", "matchmaking", "match_", "games"]),
    ("transport", &[]),
    ("session", &["transport"]),
    ("matchmaking", &["session", "match_"]),
    ("match_", &[]),
    ("games", &["match_"]),
    ("protocol", &[]),
    ("applog", &[]),
    ("metrics", &[]),
];

const THIS_FILE: &str = "boundary_tests";
const CRATE_ROOT_FILE: &str = "main";
const CRATE_PREFIX: &str = "crate::";
const SUPER_PREFIX: &str = "super::";

fn is_identifier_char(character: char) -> bool {
    character.is_ascii_alphanumeric() || character == '_'
}

fn char_before(line: &str, position: usize) -> Option<char> {
    line[..position].chars().next_back()
}

/// Returns the module names that the source names after `crate::`, and the paths that the check cannot read.
fn find_references(source: &str, is_crate_root: bool) -> (BTreeSet<String>, Vec<String>) {
    let mut modules = BTreeSet::new();
    let mut unreadable = Vec::new();
    for line in source.lines().filter(|line| !line.trim_start().starts_with("//")) {
        collect_crate_paths(line, &mut modules, &mut unreadable);
        collect_super_paths(line, &mut unreadable);
        if is_crate_root {
            collect_relative_paths(line, &mut modules);
        }
    }
    (modules, unreadable)
}

fn collect_crate_paths(line: &str, modules: &mut BTreeSet<String>, unreadable: &mut Vec<String>) {
    for (position, _) in line.match_indices(CRATE_PREFIX) {
        if char_before(line, position).is_some_and(is_identifier_char) {
            continue;
        }
        let rest = &line[position + CRATE_PREFIX.len()..];
        let name: String = rest.chars().take_while(|character| is_identifier_char(*character)).collect();
        if name.is_empty() {
            unreadable.push(format!("use one `crate::<module>` path for each use, not a group: {line}"));
            continue;
        }
        modules.insert(name);
    }
}

fn collect_super_paths(line: &str, unreadable: &mut Vec<String>) {
    for (position, _) in line.match_indices(SUPER_PREFIX) {
        let is_glob = line[position + SUPER_PREFIX.len()..].starts_with('*');
        let is_part_of_name = char_before(line, position).is_some_and(is_identifier_char);
        if !is_glob && !is_part_of_name {
            unreadable.push(format!("use `crate::<module>` or `super::*`, not another `super::` path: {line}"));
        }
    }
}

/// The crate root names modules without `crate::`, for example `app::run`.
fn collect_relative_paths(line: &str, modules: &mut BTreeSet<String>) {
    for (name, _) in ALLOWED_MODULES {
        for (position, _) in line.match_indices(&format!("{name}::")) {
            if !char_before(line, position).is_some_and(|before| is_identifier_char(before) || before == ':') {
                modules.insert(name.to_string());
            }
        }
    }
}

fn rust_files(path: &Path) -> Vec<PathBuf> {
    if path.is_file() {
        return vec![path.to_path_buf()];
    }
    let mut files = Vec::new();
    for entry in fs::read_dir(path).expect("read directory") {
        files.extend(rust_files(&entry.expect("directory entry").path()));
    }
    files
}

fn module_name(entry: &Path) -> String {
    entry.file_stem().and_then(|stem| stem.to_str()).expect("file name").to_string()
}

fn allowed_for(module: &str) -> Option<&'static [&'static str]> {
    ALLOWED_MODULES.iter().find(|(name, _)| *name == module).map(|(_, allowed)| *allowed)
}

fn check_module(module: &str, source: &str, is_crate_root: bool) -> Vec<String> {
    let Some(allowed) = allowed_for(module) else {
        return vec![format!("module {module:?} is not in the boundary table")];
    };
    let (referenced, unreadable) = find_references(source, is_crate_root);
    let mut problems = unreadable;
    for target in referenced {
        let is_permitted = target == module || SHARED_MODULES.contains(&target.as_str()) || allowed.contains(&target.as_str());
        if allowed_for(&target).is_none() {
            problems.push(format!("module {module:?} names {target:?}, which is not in the boundary table"));
        } else if !is_permitted {
            problems.push(format!("module {module:?} must not use module {target:?}"));
        }
    }
    problems
}

#[test]
fn modules_use_only_the_modules_that_the_table_allows() {
    let source_dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src");
    let mut problems = Vec::new();
    for entry in fs::read_dir(&source_dir).expect("read src") {
        let entry = entry.expect("src entry").path();
        let module = module_name(&entry);
        if module == THIS_FILE {
            continue;
        }
        for file in rust_files(&entry) {
            let source = fs::read_to_string(&file).expect("read source file");
            let found = check_module(&module, &source, module == CRATE_ROOT_FILE);
            problems.extend(found.into_iter().map(|problem| format!("{}: {problem}", file.display())));
        }
    }
    assert!(problems.is_empty(), "boundary problems:\n{}", problems.join("\n"));
}

#[test]
fn the_check_finds_a_forbidden_use() {
    let source = "use crate::session::Manager;\nfn run() { crate::transport::now(); }\n";
    assert_eq!(
        check_module("games", source, false),
        vec![
            "module \"games\" must not use module \"session\"".to_string(),
            "module \"games\" must not use module \"transport\"".to_string(),
        ]
    );
    assert!(check_module("session", source, false).is_empty());
}

#[test]
fn the_check_allows_shared_base_own_module_and_listed_modules() {
    let source = "use crate::protocol::Packet;\nuse crate::applog;\nuse crate::games::Echo;\nuse crate::match_::Game;\n";
    assert!(check_module("games", source, false).is_empty());
}

#[test]
fn the_check_rejects_group_imports_other_super_paths_and_unknown_modules() {
    assert_eq!(check_module("games", "use crate::{session, match_};\n", false).len(), 1);
    assert_eq!(check_module("games", "use super::session::Manager;\n", false).len(), 1);
    assert!(check_module("games", "use super::*;\n", false).is_empty());
    assert_eq!(check_module("brand_new", "", false).len(), 1);
    assert_eq!(check_module("games", "use crate::brand_new::X;\n", false).len(), 1);
}

#[test]
fn comments_are_not_code() {
    assert!(check_module("games", "// uses crate::session in a comment\n", false).is_empty());
}

#[test]
fn the_crate_root_may_name_only_app_and_cli() {
    assert!(check_module("main", "let cli = cli::parse(args);\nlet r = app::run(c);\n", true).is_empty());
    assert_eq!(check_module("main", "let m = session::Manager::new();\n", true).len(), 1);
    assert!(check_module("main", "mod session;\n", true).is_empty());
}
