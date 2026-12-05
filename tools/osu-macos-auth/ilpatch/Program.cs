using System;
using System.Collections.Generic;
using System.Linq;
using dnlib.DotNet;
using dnlib.DotNet.Emit;

internal static class Program
{
    private const string Filter = "Score submission is disabled";

    private static int Main(string[] args)
    {
        if (args.Length < 2)
        {
            Console.Error.WriteLine("usage: patcher <input.exe> <output.exe> [--apply]");
            return 2;
        }

        var input = args[0];
        var output = args[1];
        var apply = args.Contains("--apply");
        var patchUpdater = args.Contains("--updater");

        using var module = ModuleDefMD.Load(input);
        var stringType = new TypeRefUser(module, "System", "String",
            module.CorLibTypes.AssemblyRef);
        var containsSig = MethodSig.CreateInstance(module.CorLibTypes.Boolean,
            module.CorLibTypes.String);
        var contains = new MemberRefUser(module, "Contains", containsSig, stringType);

        var candidates = module.GetTypes()
            .SelectMany(t => t.Methods)
            .Where(m => m.Name.String.Contains("coTgk", StringComparison.Ordinal))
            .Where(m => m.MethodSig is { Params.Count: >= 1 })
            .ToList();

        var patched = 0;
        var notificationPatched = 0;
        foreach (var method in candidates)
        {
            var firstType = method.MethodSig!.Params[0].FullName;
            Console.WriteLine($"{method.DeclaringType.FullName}::{method.Name} " +
                              $"params=[{string.Join(", ", method.MethodSig.Params.Select(p => p.FullName))}] " +
                              $"rva=0x{method.RVA:X} size={method.Body?.Instructions.Count} " +
                              $"eh={method.Body?.ExceptionHandlers.Count}");
            if (!apply || firstType != "System.String" || method.Body is null)
                continue;
            if (method.Body.ExceptionHandlers.Count != 0)
            {
                Console.Error.WriteLine($"  skip {method.Name}: exception handlers");
                continue;
            }

            var body = method.Body;
            var first = body.Instructions[0];
            var block = new List<Instruction>
            {
                Instruction.Create(OpCodes.Ldarg_0),
                Instruction.Create(OpCodes.Brfalse, first),
                Instruction.Create(OpCodes.Ldarg_0),
                Instruction.Create(OpCodes.Ldstr, Filter),
                Instruction.Create(OpCodes.Callvirt, contains),
                Instruction.Create(OpCodes.Brfalse, first),
                Instruction.Create(OpCodes.Ret),
            };

            for (var i = 0; i < block.Count; i++)
                body.Instructions.Insert(i, block[i]);
            if (body.MaxStack < 3)
                body.MaxStack = 3;
            patched++;
            notificationPatched++;
            Console.WriteLine($"  patched {method.Name}");
        }

        if (!apply)
        {
            Console.WriteLine("inspect only; pass --apply to write");
            return 0;
        }

        if (patchUpdater)
        {
            const string updater = "#=zxX9i0GhTub1qVJ2GOED_N58=";
            var updaterPatched = 0;
            updaterPatched += PatchReturn(module, updater, "#=zG_ye0VY=", 0);
            updaterPatched += PatchReturn(module, updater, "#=z7S0vTsMDYG7r", 0);
            updaterPatched += PatchReturn(module, updater, "#=zH8KsL1E=", 0);
            patched += updaterPatched;
            if (updaterPatched != 3)
            {
                Console.Error.WriteLine(
                    $"expected 3 updater methods, patched {updaterPatched}; refusing partial patch");
                return 1;
            }
        }

        if (notificationPatched < 2)
        {
            Console.Error.WriteLine(
                $"expected 2 string notification overloads, patched {notificationPatched}; " +
                "refusing partial patch");
            return 1;
        }

        module.Write(output);
        Console.WriteLine($"wrote {output} ({patched} methods patched)");
        return 0;
    }

    private static int PatchReturn(ModuleDef module, string typeName, string name, int value)
    {
        var count = 0;
        foreach (var method in module.GetTypes()
                     .Where(t => t.Name.String == typeName)
                     .SelectMany(t => t.Methods)
                     .Where(m => m.Name.String == name))
        {
            if (method.Body is null)
                continue;
            var first = method.Body.Instructions[0];
            method.Body.Instructions.Insert(0, value == 0
                ? Instruction.Create(OpCodes.Ldc_I4_0)
                : Instruction.Create(OpCodes.Ldc_I4, value));
            method.Body.Instructions.Insert(1, Instruction.Create(OpCodes.Ret));
            count++;
            Console.WriteLine($"updater disable: {method.DeclaringType.FullName}::{method.Name} " +
                              $"({method.MethodSig})");
        }
        return count;
    }
}
