// Golden generator for internal/pp/{beatmap,strain} tests. Decodes .osu files,
// slider paths, LegacyRandom sequences, DiffUtils and the strain skills with
// ppy/osu itself and records every float bit-exactly. Run through gen.sh.

using System.Reflection;
using System.Text.Json;
using osu.Game.Audio;
using osu.Game.Beatmaps;
using osu.Game.Beatmaps.ControlPoints;
using osu.Game.Beatmaps.Formats;
using osu.Game.Beatmaps.Legacy;
using osu.Game.IO;
using osu.Game.Rulesets.Catch;
using osu.Game.Rulesets.Difficulty.Preprocessing;
using osu.Game.Rulesets.Difficulty.Skills;
using osu.Game.Rulesets.Difficulty.Utils;
using osu.Game.Rulesets.Mania;
using osu.Game.Rulesets.Mods;
using osu.Game.Rulesets.Objects;
using osu.Game.Rulesets.Objects.Legacy;
using osu.Game.Rulesets.Objects.Types;
using osu.Game.Rulesets.Osu;
using osu.Game.Rulesets.Taiko;
using osu.Game.Utils;
using osuTK;

internal static class Program
{
    private static readonly JsonSerializerOptions json = new() { WriteIndented = false };

    private static int Main(string[] args)
    {
        // The decoder resolves Mode through the ruleset store, which only sees loaded ruleset assemblies.
        _ = new object[] { new OsuRuleset(), new TaikoRuleset(), new CatchRuleset(), new ManiaRuleset() };

        string mapsDir = args[0];
        string outDir = args[1];

        Directory.CreateDirectory(outDir);
        foreach (string file in Directory.GetFiles(mapsDir, "*.osu").Order())
            write(Path.Combine(outDir, Path.GetFileNameWithoutExtension(file) + ".json"), decodeMap(file));

        if (args.Length > 2)
        {
            foreach (string file in Directory.GetFiles(args[2], "*.osu", SearchOption.AllDirectories).Order())
            {
                string rel = Path.GetRelativePath(args[2], file);
                string dest = Path.Combine(outDir, "shared", Path.ChangeExtension(rel, ".json"));
                Directory.CreateDirectory(Path.GetDirectoryName(dest)!);
                write(dest, decodeMap(file));
            }
        }

        write(Path.Combine(outDir, "legacy-random.json"), legacyRandom());
        write(Path.Combine(outDir, "diffutils.json"), diffUtils());
        write(Path.Combine(outDir, "skills.json"), skills());
        write(Path.Combine(outDir, "libm.json"), libm());
        return 0;
    }

    // Math.Exp/Log/Log10/Pow straight from the C library, over ranges diffcalc
    // hits plus the special cases.
    private static object libm()
    {
        var rng = new Random(20261206);
        var unary = new List<double> { 0, -0.0, 1, -1, 0.5, 2, double.Epsilon, double.MaxValue, double.PositiveInfinity, double.NegativeInfinity, double.NaN, 709.78, 709.79, -745.1, -745.2, -708.5, 1e-300, 4.9e-320, 1 - 1e-16, 1 + 2.2e-16, 0.9375, 1.064 };
        for (int i = 0; i < 1500; i++)
        {
            unary.Add((rng.NextDouble() - 0.5) * 6);
            unary.Add(1 + (rng.NextDouble() - 0.5) * 0.2);
            unary.Add(Math.ScaleB(rng.NextDouble() + 0.5, rng.Next(-1074, 1024)) * (rng.Next(8) == 0 ? -1 : 1));
            unary.Add((rng.NextDouble() - 0.5) * 1500);
            unary.Add(rng.NextDouble() * 2000);
        }

        var pow = new List<(double, double)>
        {
            (0, 0), (0, -1), (-0.0, -3), (-0.0, 3), (-2, 3), (-2, 0.5), (-2, 2), (1, double.NaN), (double.NaN, 0), (-1, double.PositiveInfinity),
            (0.5, double.PositiveInfinity), (2, double.NegativeInfinity), (double.PositiveInfinity, -1), (double.NegativeInfinity, 3), (10, 400), (10, -400),
            (2, -1074), (2, -1075), (0.999999, 1e18), (1.5, 1e-70), (4.9e-320, 0.5), (-4.9e-320, 3), (-8, 1.0 / 3),
        };
        for (int i = 0; i < 3000; i++)
        {
            double x = rng.Next(4) switch
            {
                0 => rng.NextDouble() * 10,
                1 => rng.NextDouble() * 2000,
                2 => 1 + (rng.NextDouble() - 0.5) * 0.1,
                _ => Math.ScaleB(rng.NextDouble() + 0.5, rng.Next(-1074, 1024)),
            };
            double y = rng.Next(4) switch
            {
                0 => (rng.NextDouble() - 0.5) * 10,
                1 => rng.Next(-12, 13),
                2 => (rng.NextDouble() - 0.5) * 2000,
                _ => 1.0 / rng.Next(1, 20),
            };
            if (rng.Next(10) == 0)
            {
                x = -x;
                y = Math.Round(y);
            }

            pow.Add((x, y));
        }

        return new
        {
            unary = unary.Select(x => new[] { d(x), d(Math.Exp(x)), d(Math.Log(x)), d(Math.Log10(x)) }),
            pow = pow.Select(p => new[] { d(p.Item1), d(p.Item2), d(Math.Pow(p.Item1, p.Item2)) }),
        };
    }

    private static void write(string path, object value) => File.WriteAllText(path, JsonSerializer.Serialize(value, json) + "\n");

    private static string d(double v) => "0x" + BitConverter.DoubleToUInt64Bits(v).ToString("x16");
    private static uint f(float v) => BitConverter.SingleToUInt32Bits(v);

    private static object? decodeMap(string file)
    {
        using var stream = new LineBufferedReader(File.OpenRead(file));
        Beatmap beatmap;

        try
        {
            beatmap = Decoder.GetDecoder<Beatmap>(stream).Decode(stream);
        }
        catch (Exception e)
        {
            return new Dictionary<string, object?> { ["error"] = e.GetType().Name };
        }

        var cpi = (LegacyControlPointInfo)beatmap.ControlPointInfo;

        return new Dictionary<string, object?>
        {
            ["formatVersion"] = beatmap.BeatmapVersion,
            ["mode"] = beatmap.BeatmapInfo.Ruleset.OnlineID,
            ["stackLeniency"] = f(beatmap.StackLeniency),
            ["specialStyle"] = beatmap.SpecialStyle,
            ["difficulty"] = new Dictionary<string, object>
            {
                ["hp"] = f(beatmap.Difficulty.DrainRate),
                ["cs"] = f(beatmap.Difficulty.CircleSize),
                ["od"] = f(beatmap.Difficulty.OverallDifficulty),
                ["ar"] = f(beatmap.Difficulty.ApproachRate),
                ["sliderMultiplier"] = d(beatmap.Difficulty.SliderMultiplier),
                ["sliderTickRate"] = d(beatmap.Difficulty.SliderTickRate),
            },
            ["timing"] = cpi.TimingPoints.Select(p => new object[] { d(p.Time), d(p.BeatLength), p.TimeSignature.Numerator, p.OmitFirstBarLine }),
            ["difficultyPoints"] = cpi.DifficultyPoints.Select(p => new object[] { d(p.Time), d(p.SliderVelocity), p.GenerateTicks }),
            ["effect"] = cpi.EffectPoints.Select(p => new object[] { d(p.Time), p.KiaiMode, d(p.ScrollSpeed) }),
            ["sample"] = cpi.SamplePoints.Select(p => new object[] { d(p.Time), p.SampleBank, p.SampleVolume, customBank(p) }),
            ["breaks"] = beatmap.Breaks.Select(b => new[] { d(b.StartTime), d(b.EndTime) }),
            ["probes"] = probeTimes(beatmap).Select(t => new object[]
            {
                d(t), d(cpi.TimingPointAt(t).Time), d(cpi.DifficultyPointAt(t).Time), d(cpi.EffectPointAt(t).Time), d(cpi.SamplePointAt(t).Time),
            }),
            ["objects"] = beatmap.HitObjects.Select(hitObject),
        };
    }

    private static int customBank(SampleControlPoint p) =>
        (int)(p.GetType().GetField("CustomSampleBank", BindingFlags.Public | BindingFlags.Instance)?.GetValue(p) ?? 0);

    private static IEnumerable<double> probeTimes(Beatmap beatmap)
    {
        var times = new SortedSet<double> { -1000, 0, 1e9 };
        foreach (var cp in beatmap.ControlPointInfo.AllControlPoints)
        {
            times.Add(cp.Time - 1);
            times.Add(cp.Time);
            times.Add(cp.Time + 0.5);
        }

        return times;
    }

    private static object hitObject(HitObject h)
    {
        var o = new Dictionary<string, object?>
        {
            ["kind"] = h.GetType().Name,
            ["x"] = f(((IHasPosition)h).Position.X),
            ["y"] = f(((IHasPosition)h).Position.Y),
            ["start"] = d(h.StartTime),
            ["end"] = d(h.GetEndTime()),
            ["type"] = (int)((IHasLegacyHitObjectType)h).LegacyType,
            ["newCombo"] = ((IHasCombo)h).NewCombo,
            ["comboOffset"] = ((IHasCombo)h).ComboOffset,
            ["samples"] = samples(h.Samples),
        };

        if (h is IHasPathWithRepeats s)
        {
            var path = s.Path;
            var optimised = new SliderPath(path.ControlPoints.Select(c => new PathControlPoint(c.Position, c.Type)).ToArray(), path.ExpectedDistance.Value)
            {
                OptimiseCatmull = true,
            };

            o["slider"] = new Dictionary<string, object?>
            {
                ["controlPoints"] = path.ControlPoints.Select(c => new object?[] { f(c.Position.X), f(c.Position.Y), pathType(c.Type) }),
                ["expectedDistance"] = path.ExpectedDistance.Value is double e ? d(e) : null,
                ["repeatCount"] = s.RepeatCount,
                ["velocity"] = d((double)h.GetType().GetField("Velocity")!.GetValue(h)!),
                ["sliderVelocityMultiplier"] = d(((IHasSliderVelocity)h).SliderVelocityMultiplier),
                ["generateTicks"] = ((IHasGenerateTicks)h).GenerateTicks,
                ["nodeSamples"] = s.NodeSamples.Select(samples),
                ["path"] = pathData(path),
                ["optimisedPath"] = pathData(optimised),
            };
        }

        return o;
    }

    private static object pathData(SliderPath path)
    {
        double[] progress = [-0.5, 0, 0.001, 0.1, 0.25, 1.0 / 3, 0.5, 0.75, 0.999, 1, 1.5];

        return new Dictionary<string, object>
        {
            ["distance"] = d(path.Distance),
            ["calculatedDistance"] = d(path.CalculatedDistance),
            ["vertexCount"] = path.CalculatedPath.Count,
            ["vertexHash"] = vertexHash(path.CalculatedPath),
            ["positions"] = progress.Select(p => new object[] { d(p), f(path.PositionAt(p).X), f(path.PositionAt(p).Y) }),
            ["segmentEnds"] = path.GetSegmentEnds().Select(d),
        };
    }

    // FNV-1a over the float bits of every vertex; mirrored by vertexHash in golden_test.go.
    private static string vertexHash(IReadOnlyList<Vector2> vertices)
    {
        ulong h = 14695981039346656037;

        foreach (var v in vertices)
        {
            foreach (uint bits in new[] { f(v.X), f(v.Y) })
            {
                for (int i = 0; i < 4; i++)
                {
                    h ^= (bits >> (8 * i)) & 0xff;
                    h *= 1099511628211;
                }
            }
        }

        return "0x" + h.ToString("x16");
    }

    private static string? pathType(PathType? t)
    {
        if (t == null)
            return null;

        return t.Value.Type switch
        {
            SplineType.Catmull => "C",
            SplineType.Linear => "L",
            SplineType.PerfectCurve => "P",
            _ => t.Value.Degree is int degree ? $"B{degree}" : "B",
        };
    }

    private static object samples(IEnumerable<HitSampleInfo> list) => list.Select(s => new object?[]
    {
        s.Name, s.Bank, s.Volume, s.EditorAutoBank,
        s is ConvertHitObjectParser.LegacyHitSampleInfo l ? l.CustomSampleBank : -1,
        s is ConvertHitObjectParser.LegacyHitSampleInfo l2 && l2.IsLayered,
        s is ConvertHitObjectParser.FileHitSampleInfo file ? file.Filename : null,
    }).ToArray();

    private static object legacyRandom()
    {
        int[] seeds = [0, 1, 1337, -1, int.MaxValue, int.MinValue, 123456789];

        return seeds.Select(seed =>
        {
            var r = new LegacyRandom(seed);
            var ops = new List<object>();

            for (int i = 0; i < 64; i++)
            {
                switch (i % 8)
                {
                    case 0: ops.Add(new object[] { "uint", r.NextUInt() }); break;
                    case 1: ops.Add(new object[] { "next", r.Next() }); break;
                    case 2: ops.Add(new object[] { "double", d(r.NextDouble()) }); break;
                    case 3: ops.Add(new object[] { "upper", r.Next(1000) }); break;
                    case 4: ops.Add(new object[] { "range", r.Next(-50, 70) }); break;
                    case 5: ops.Add(new object[] { "rangeF", r.Next(0.5, 7.25) }); break;
                    default:
                        for (int b = 0; b < 37; b++)
                            ops.Add(new object[] { "bool", r.NextBool() });
                        break;
                }
            }

            return new Dictionary<string, object> { ["seed"] = seed, ["ops"] = ops };
        }).ToArray();
    }

    private static object diffUtils()
    {
        double[] xs = [-3, -1.5, -1, -0.999, -0.5, -0.1, 0, 1e-9, 0.1, 0.3275911, 0.5, 0.84, 0.85, 0.9, 0.999, 1, 1.2, 2.5, 7, 40];

        return xs.Select(x => new Dictionary<string, object>
        {
            ["x"] = d(x),
            ["erf"] = d(DiffUtils.Erf(x)),
            ["erfc"] = d(DiffUtils.Erfc(x)),
            ["erfInv"] = d(DiffUtils.ErfInv(x)),
            ["erfcInv"] = d(DiffUtils.ErfcInv(x)),
            ["logistic"] = d(DiffUtils.Logistic(x, 0.88, 10, 1.1)),
            ["logisticExp"] = d(DiffUtils.Logistic(x, 2.5)),
            ["bell"] = d(DiffUtils.BellCurve(x, 0.4, 1.7, 3)),
            ["smoothstep"] = d(DiffUtils.Smoothstep(x, -0.5, 1.5)),
            ["smootherstep"] = d(DiffUtils.Smootherstep(x, -0.5, 1.5)),
            ["smoothstepBell"] = d(DiffUtils.SmoothstepBellCurve(x, 0.3, 0.9)),
            ["smoothstepBellUnit"] = d(DiffUtils.SmoothstepBellCurve(x)),
            ["reverseLerp"] = d(DiffUtils.ReverseLerp(x, -0.5, 1.5)),
            ["norm"] = d(DiffUtils.Norm(1.5, x, 2, 3.5)),
            ["bpmToMs"] = d(DiffUtils.BPMToMilliseconds(x * 100 + 180)),
            ["bpmToMs2"] = d(DiffUtils.BPMToMilliseconds(x * 100 + 180, 2)),
            ["msToBpm"] = d(DiffUtils.MillisecondsToBPM(x * 10 + 75)),
            ["msToBpm3"] = d(DiffUtils.MillisecondsToBPM(x * 10 + 75, 3)),
            ["pow3"] = d(DiffUtils.Pow(x, 3)),
            ["pow7"] = d(DiffUtils.Pow(x, 7)),
            ["powD"] = d(DiffUtils.Pow(Math.Abs(x), 0.83)),
            ["difficultyRange"] = d(IBeatmapDifficultyInfo.DifficultyRange(x * 3 + 5, 1800, 1200, 450)),
            ["difficultyRangeInt"] = IBeatmapDifficultyInfo.DifficultyRangeInt(x * 3 + 5, new DifficultyRange(80, 50, 20)),
            ["inverseDifficultyRange"] = d(IBeatmapDifficultyInfo.InverseDifficultyRange(x * 300 + 1200, 1800, 1200, 450)),
        }).ToArray();
    }

    // Synthetic objects: times drawn from LegacyRandom so the Go test can rebuild them.
    private static List<DifficultyHitObject> syntheticObjects(double clockRate)
    {
        var r = new LegacyRandom(42);
        var hitObjects = new List<HitObject>();
        double t = 137;

        for (int i = 0; i < 400; i++)
        {
            int gap = r.Next(8) switch
            {
                0 => 0,
                1 => r.Next(900, 2500),
                _ => r.Next(40, 260),
            };
            t += gap;
            var h = new HitObject { StartTime = t };
            h.ApplyDefaults(new ControlPointInfo(), new BeatmapDifficulty());
            hitObjects.Add(h);
        }

        var objects = new List<DifficultyHitObject>();
        for (int i = 1; i < hitObjects.Count; i++)
            objects.Add(new DifficultyHitObject(hitObjects[i], hitObjects[i - 1], clockRate, objects, objects.Count));
        return objects;
    }

    private static object skills()
    {
        var result = new List<object>();

        foreach (double clockRate in new[] { 1.0, 1.5, 0.75 })
        {
            var objects = syntheticObjects(clockRate);
            var decay = new TestDecaySkill();
            var strain = new TestStrainSkill();
            var harmonic = new TestHarmonicSkill();
            var variable = new TestVariableSkill();

            foreach (var o in objects)
            {
                decay.Process(o);
                strain.Process(o);
                harmonic.Process(o);
                variable.Process(o);
            }

            double decayValue = decay.DifficultyValue();
            double strainValue = strain.DifficultyValue();
            double harmonicValue = harmonic.DifficultyValue();
            var variablePeaks = variable.GetCurrentStrainPeaks().ToList();

            result.Add(new Dictionary<string, object>
            {
                ["clockRate"] = d(clockRate),
                ["times"] = objects.Select(o => d(o.StartTime)),
                ["deltas"] = objects.Select(o => d(o.DeltaTime)),
                ["decay"] = new Dictionary<string, object>
                {
                    ["value"] = d(decayValue),
                    ["count"] = d(decay.CountTopWeightedStrains(decayValue)),
                    ["peaks"] = decay.GetCurrentStrainPeaks().Select(d),
                    ["objects"] = decay.GetObjectDifficulties().Select(d),
                },
                ["strain"] = new Dictionary<string, object>
                {
                    ["value"] = d(strainValue),
                    ["count"] = d(strain.CountTopWeightedStrains(strainValue)),
                    ["peaks"] = strain.GetCurrentStrainPeaks().Select(d),
                    ["objects"] = strain.GetObjectDifficulties().Select(d),
                },
                ["harmonic"] = new Dictionary<string, object>
                {
                    ["value"] = d(harmonicValue),
                    ["count"] = d(harmonic.CountTopWeightedObjectDifficulties(harmonicValue)),
                    ["weightSum"] = d(harmonic.WeightSum),
                    ["objects"] = harmonic.GetObjectDifficulties().Select(d),
                },
                ["variable"] = new Dictionary<string, object>
                {
                    ["count"] = d(variable.CountTopWeightedStrains(1234.5)),
                    ["peaks"] = variablePeaks.Select(p => new[] { d(p.Value), d(p.SectionLength) }),
                    ["objects"] = variable.GetObjectDifficulties().Select(d),
                },
            });
        }

        return result;
    }

    // Strain functions shared with the Go test (internal/pp/strain/golden_test.go).
    internal static double StrainOf(DifficultyHitObject o) => 100.0 / (o.DeltaTime + 25) + (o.Index % 7) * 0.3;

    private class TestDecaySkill : StrainDecaySkill
    {
        public TestDecaySkill()
            : base(Array.Empty<Mod>())
        {
        }

        protected override double SkillMultiplier => 1.7;
        protected override double StrainDecayBase => 0.3;
        protected override double StrainValueOf(DifficultyHitObject current) => StrainOf(current);
    }

    private class TestStrainSkill : StrainSkill
    {
        private double currentStrain;

        public TestStrainSkill()
            : base(Array.Empty<Mod>())
        {
        }

        protected override double DecayWeight => 0.94;
        protected override int SectionLength => 750;

        private static double strainDecay(double ms) => Math.Pow(0.2, ms / 1000);

        protected override double CalculateInitialStrain(double time, DifficultyHitObject current) =>
            currentStrain * strainDecay(time - current.Previous(0).StartTime);

        protected override double StrainValueAt(DifficultyHitObject current)
        {
            currentStrain *= strainDecay(current.DeltaTime);
            currentStrain += StrainOf(current) * 2.3;
            return currentStrain;
        }
    }

    private class TestHarmonicSkill : HarmonicSkill
    {
        public TestHarmonicSkill()
            : base(Array.Empty<Mod>())
        {
        }

        public double WeightSum => ObjectWeightSum;

        protected override double HarmonicScale => 20;
        protected override double DecayExponent => 0.9;
        protected override double ObjectDifficultyOf(DifficultyHitObject current) => current.Index % 5 == 0 ? 0 : StrainOf(current);
    }

    private class TestVariableSkill : VariableLengthStrainSkill
    {
        private double currentStrain;

        public TestVariableSkill()
            : base(Array.Empty<Mod>())
        {
        }

        private static double strainDecay(double ms) => Math.Pow(0.15, ms / 1000);

        protected override double CalculateInitialStrain(double time, DifficultyHitObject current) =>
            currentStrain * strainDecay(time - current.Previous(0).StartTime);

        protected override double StrainValueAt(DifficultyHitObject current)
        {
            currentStrain *= strainDecay(current.DeltaTime);
            currentStrain += StrainOf(current) * 25;
            return currentStrain;
        }

        public override double DifficultyValue() => 0;
    }
}
