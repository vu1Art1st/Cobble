// Ghidra headless exporter used by the Cobble worker.
// Usage: -postScript CobbleExport.java <pseudocode|xrefs|strings> <comma-separated selectors>

import java.util.ArrayList;
import java.util.List;

import ghidra.app.decompiler.DecompInterface;
import ghidra.app.decompiler.DecompileResults;
import ghidra.app.decompiler.DecompiledFunction;
import ghidra.app.script.GhidraScript;
import ghidra.program.model.address.Address;
import ghidra.program.model.data.StringDataInstance;
import ghidra.program.model.listing.Data;
import ghidra.program.model.listing.Function;
import ghidra.program.model.listing.FunctionIterator;
import ghidra.program.model.symbol.Reference;
import ghidra.program.model.symbol.ReferenceIterator;

public class CobbleExport extends GhidraScript {
	@Override
	public void run() throws Exception {
		String[] args = getScriptArgs();
		String mode = args.length > 0 ? args[0].trim().toLowerCase() : "pseudocode";
		String selectorText = args.length > 1 ? args[1] : "";
		Function[] functions = selectFunctions(selectorText);
		println("COBBLE_GHIDRA mode=" + mode + " functions=" + functions.length);

		DecompInterface decompiler = null;
		if ("pseudocode".equals(mode)) {
			decompiler = new DecompInterface();
			decompiler.openProgram(currentProgram);
		}
		try {
			for (Function function : functions) {
				println("=== FUNCTION " + function.getName() + " @ " + function.getEntryPoint() + " ===");
				if ("pseudocode".equals(mode)) {
					DecompileResults results = decompiler.decompileFunction(function, 60, monitor);
					DecompiledFunction decompiled = results == null ? null : results.getDecompiledFunction();
					if (decompiled != null) {
						println(decompiled.getC());
					} else {
						println("DECOMPILE_FAILED " + (results == null ? "no results" : results.getErrorMessage()));
					}
				} else if ("xrefs".equals(mode)) {
					ReferenceIterator refs = currentProgram.getReferenceManager().getReferencesTo(function.getEntryPoint());
					while (refs.hasNext()) {
						Reference ref = refs.next();
						println(ref.getFromAddress() + " " + ref.getReferenceType());
					}
				}
			}
			if ("strings".equals(mode)) {
				printStrings();
			}
		} finally {
			if (decompiler != null) {
				decompiler.dispose();
			}
		}
	}

	private Function[] selectFunctions(String selectorText) {
		List<Function> selected = new ArrayList<>();
		if (selectorText != null && !selectorText.trim().isEmpty()) {
			for (String raw : selectorText.split(",")) {
				String selector = raw.trim();
				if (selector.isEmpty()) {
					continue;
				}
				Function function = resolveFunction(selector);
				if (function != null && !selected.contains(function)) {
					selected.add(function);
				}
			}
		} else {
			FunctionIterator iterator = currentProgram.getFunctionManager().getFunctions(true);
			while (iterator.hasNext() && selected.size() < 20) {
				selected.add(iterator.next());
			}
		}
		if (selected.isEmpty()) {
			FunctionIterator iterator = currentProgram.getFunctionManager().getFunctions(true);
			while (iterator.hasNext() && selected.size() < 50) {
				selected.add(iterator.next());
			}
		}
		return selected.toArray(new Function[0]);
	}

	private Function resolveFunction(String selector) {
		Address address = null;
		try {
			address = toAddr(Long.decode(selector));
		}
		catch (NumberFormatException ignored) {
			address = toAddr(selector);
		}
		if (address != null) {
			Function atAddress = getFunctionAt(address);
			if (atAddress != null) {
				return atAddress;
			}
			Function containing = getFunctionContaining(address);
			if (containing != null) {
				return containing;
			}
		}
		FunctionIterator iterator = currentProgram.getFunctionManager().getFunctions(true);
		while (iterator.hasNext()) {
			Function function = iterator.next();
			if (selector.equals(function.getName())) {
				return function;
			}
		}
		return null;
	}

	private void printStrings() {
		int shown = 0;
		for (Data data : currentProgram.getListing().getDefinedData(true)) {
			StringDataInstance instance = StringDataInstance.getStringDataInstance(data);
			if (instance == null || instance.getStringValue() == null) {
				continue;
			}
			println(data.getAddress() + " " + instance.getStringValue());
			shown++;
			if (shown >= 500) {
				return;
			}
		}
	}
}
