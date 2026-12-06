// Golden oracle for bonsai's internal/pp: computes official difficulty and performance
// attributes with ppy/osu itself. Run through generate.sh, never by hand.

using System.Globalization;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text.Encodings.Web;
using System.Text.Json;
using System.Text.RegularExpressions;
using osu.Framework.Audio.Track;
using osu.Framework.Graphics.Textures;
using osu.Game.Beatmaps;
using osu.Game.Beatmaps.Formats;
using osu.Game.Beatmaps.Legacy;
using osu.Game.Database;
using osu.Game.IO;
using osu.Game.Rulesets;
using osu.Game.Rulesets.Catch;
using osu.Game.Rulesets.Catch.Objects;
using osu.Game.Rulesets.Difficulty;
using osu.Game.Rulesets.Mania;
using osu.Game.Rulesets.Mania.Objects;
using osu.Game.Rulesets.Mods;
using osu.Game.Rulesets.Osu;
using osu.Game.Rulesets.Osu.Objects;
using osu.Game.Rulesets.Scoring;
using osu.Game.Rulesets.Scoring.Legacy;
using osu.Game.Rulesets.Taiko;
using osu.Game.Rulesets.Taiko.Objects;
using osu.Game.Scoring;
using osu.Game.Scoring.Legacy;
using osu.Game.Skinning;
using JsonPropertyAttribute = Newtonsoft.Json.JsonPropertyAttribute;

namespace PpOracle;

internal record ModSet(string Label, int Bits);

internal record MapSpec(string File, bool Full);

internal record ModeSpec(int Id, string Name, MapSpec[] Maps, ModSet[] FullMods, ModSet[] ReducedMods, ModSet[] ConvertOnlyMods);

/// <summary>Stable-style hit counts plus the lazer-only slider counts bonsai receives.</summary>
internal record Counts(int N300, int N100, int N50, int NGeki, int NKatu, int NMiss, int SliderTailMiss = 0, int LargeTickMiss = 0);

internal record Shape(string Name, Counts Counts, int Combo, long LegacyTotalScore = 0);

internal static class Program
{
    private static readonly Ruleset[] rulesets = [new OsuRuleset(), new TaikoRuleset(), new CatchRuleset(), new ManiaRuleset()];

    private static readonly ModSet[] reduced_mods =
    [
        new("NM", 0), new("DT", 64), new("HT", 256), new("HR", 16), new("EZ", 2), new("HDDT", 72),
    ];

    private static readonly ModSet[] common_full_mods =
    [
        new("NM", 0), new("NF", 1), new("EZ", 2), new("HD", 8), new("HR", 16), new("DT", 64), new("HT", 256), new("FL", 1024),
        new("HDHR", 24), new("HDDT", 72), new("HDHRDT", 88), new("EZDT", 66), new("HDFL", 1032), new("NC", 576),
    ];

    private static readonly ModeSpec[] modes =
    [
        new(0, "osu",
            [
                new("maps/osu/diffcalc-test.osu", true), new("maps/osu/801165.osu", true),
                new("maps/osu/zero-length-sliders.osu", false), new("maps/osu/very-fast-slider.osu", false), new("maps/osu/nan-slider.osu", false),
                new("maps/osu/old-stacking.osu", false), new("maps/osu/repeat-slider.osu", false), new("maps/osu/multi-segment-slider.osu", false),
            ],
            [.. common_full_mods, new("TD", 4), new("SO", 4096), new("HDHRDTFL", 1112)], reduced_mods, []),
        new(1, "taiko",
            [
                new("maps/taiko/diffcalc-test.osu", true), new("maps/osu/801165.osu", true),
                new("maps/taiko/diffcalc-test-strong.osu", false), new("maps/taiko/slider-generating-drumroll.osu", false),
                new("maps/taiko/slider-conversion-v14.osu", false), new("maps/taiko/slider-conversion-v6.osu", false),
            ],
            common_full_mods, reduced_mods, []),
        new(2, "catch",
            [
                new("maps/catch/diffcalc-test.osu", true), new("maps/osu/801165.osu", true), new("maps/catch/871815.osu", true),
                new("maps/catch/basic-hyperdash.osu", false), new("maps/catch/hardrock-repeat-slider.osu", false), new("maps/catch/hardrock-stream.osu", false),
                new("maps/catch/tiny-ticks.osu", false), new("maps/catch/v8-tick-distance.osu", false),
            ],
            common_full_mods, reduced_mods, []),
        new(3, "mania",
            [
                new("maps/mania/diffcalc-test.osu", true), new("maps/osu/801165.osu", true), new("maps/mania/1450162.osu", true),
                new("maps/mania/4869637.osu", true),
                new("maps/mania/4K.osu", false), new("maps/mania/7K.osu", false), new("maps/mania/mania-slider.osu", false),
            ],
            [.. common_full_mods, new("MR", 1 << 30), new("HDMR", 8 | 1 << 30)], reduced_mods,
            [new("4K", 1 << 15), new("7K", 1 << 18), new("4KDT", 1 << 15 | 64), new("7KHT", 1 << 18 | 256), new("1K", 1 << 26), new("9K", 1 << 24)]),
    ];

    private static int Main(string[] args)
    {
        if (args.Length != 2)
        {
            Console.Error.WriteLine("usage: pporacle <testdata-dir> <ppy-osu-dir>");
            return 2;
        }

        CultureInfo.DefaultThreadCurrentCulture = CultureInfo.InvariantCulture;
        CultureInfo.CurrentCulture = CultureInfo.InvariantCulture;

        string testdata = args[0];
        string osuRoot = args[1];

        bool sane = sanityCheck(testdata, osuRoot);

        Directory.CreateDirectory(Path.Combine(testdata, "golden"));

        foreach (var mode in modes)
        {
            int count = writeGolden(testdata, mode);
            Console.WriteLine($"golden/{mode.Name}.json: {count} cases");
        }

        File.WriteAllText(Path.Combine(testdata, "golden", "SOURCE"),
            $"ppy/osu commit: {Environment.GetEnvironmentVariable("OSU_COMMIT") ?? "unknown"}\n"
            + $"runtime: {RuntimeInformation.FrameworkDescription} {RuntimeInformation.RuntimeIdentifier} ({RuntimeInformation.ProcessArchitecture})\n"
            + "generator: tools/pporacle/generate.sh\n");

        return sane ? 0 : 1;
    }

    // Checks the oracle against the hardcoded values in ppy/osu's *DifficultyCalculatorTest.cs,
    // loading maps exactly like DifficultyCalculatorTest.GetBeatmap does.
    private static bool sanityCheck(string testdata, string osuRoot)
    {
        bool ok = true;
        var testCase = new Regex(@"\[TestCase\(([0-9.eE+-]+)d?, (\d+), ""([^""]+)""\)\]");
        var method = new Regex(@"public void (\w+)\(");

        foreach (var mode in modes)
        {
            var ruleset = rulesets[mode.Id];
            string cls = ruleset.RulesetInfo.ShortName switch
            {
                "osu" => "Osu", "taiko" => "Taiko", "fruits" => "Catch", _ => "Mania",
            };
            string path = Path.Combine(osuRoot, $"osu.Game.Rulesets.{cls}.Tests", $"{cls}DifficultyCalculatorTest.cs");

            var pending = new List<(double star, int combo, string name)>();

            foreach (string line in File.ReadLines(path))
            {
                var tc = testCase.Match(line);

                if (tc.Success)
                {
                    pending.Add((double.Parse(tc.Groups[1].Value, CultureInfo.InvariantCulture), int.Parse(tc.Groups[2].Value), tc.Groups[3].Value));
                    continue;
                }

                var m = method.Match(line);
                if (!m.Success)
                    continue;

                Mod[]? mods = m.Groups[1].Value switch
                {
                    "Test" => [],
                    "TestClockRateAdjusted" => [ruleset.CreateMod<ModDoubleTime>()!],
                    "TestClassicMod" => [ruleset.CreateMod<ModClassic>()!],
                    _ => null,
                };

                if (mods != null)
                {
                    foreach (var (star, combo, name) in pending)
                    {
                        string map = Path.Combine(testdata, "maps", mode.Name, name + ".osu");

                        if (!File.Exists(map))
                        {
                            Console.WriteLine($"sanity {mode.Name}/{name} {m.Groups[1].Value}: SKIP (map not vendored)");
                            continue;
                        }

                        var attrs = ruleset.CreateDifficultyCalculator(OracleWorkingBeatmap.ForTest(map, ruleset)).Calculate(mods);
                        double diff = Math.Abs(attrs.StarRating - star);
                        bool pass = diff <= 0.00001 && attrs.MaxCombo == combo;
                        ok &= pass;
                        Console.WriteLine($"sanity {mode.Name}/{name} {m.Groups[1].Value}: {(pass ? "OK" : "FAIL")} "
                                          + $"sr={attrs.StarRating:R} expected={star:R} |diff|={diff:E2} combo={attrs.MaxCombo} expected={combo}");
                    }
                }

                pending.Clear();
            }
        }

        return ok;
    }

    private static int writeGolden(string testdata, ModeSpec mode)
    {
        var ruleset = rulesets[mode.Id];
        int count = 0;

        using var stream = File.Create(Path.Combine(testdata, "golden", mode.Name + ".json"));
        using var w = new Utf8JsonWriter(stream, new JsonWriterOptions { Indented = true, Encoder = JavaScriptEncoder.UnsafeRelaxedJsonEscaping });

        w.WriteStartArray();

        foreach (var map in mode.Maps)
        {
            var working = new OracleWorkingBeatmap(Path.Combine(testdata, map.File));
            bool isConvert = working.BeatmapInfo.Ruleset.OnlineID != mode.Id;
            string mapName = map.File["maps/".Length..^".osu".Length];

            var modSets = (map.Full ? mode.FullMods : mode.ReducedMods).Concat(isConvert ? mode.ConvertOnlyMods : []);

            foreach (var modSet in modSets)
            {
                foreach (bool classic in new[] { true, false })
                {
                    Mod[] mods = ruleset.ConvertFromLegacyMods((LegacyMods)modSet.Bits).ToArray();
                    if (classic)
                        mods = [.. mods, ruleset.CreateMod<ModClassic>()!];

                    var playable = working.GetPlayableBeatmap(ruleset.RulesetInfo, mods);
                    var difficulty = ruleset.CreateDifficultyCalculator(working).Calculate(mods);

                    foreach (var shape in shapes(mode.Id, ruleset, working, playable, mods, difficulty.MaxCombo, classic, map.Full))
                    {
                        var score = buildScore(ruleset, working, playable, mods, classic, shape);
                        var performance = ruleset.CreatePerformanceCalculator()!.Calculate(score, difficulty);

                        writeCase(w, $"{mapName} {modSet.Label} {(classic ? "CL" : "LZ")} {shape.Name}", map.File, mode.Id, modSet.Bits, classic,
                            shape, score, difficulty, performance);
                        count++;
                    }
                }
            }
        }

        w.WriteEndArray();
        return count;
    }

    // Builds the ScoreInfo the way osu! does for an imported score: stable counts go through
    // ScoreInfoExtensions.SetCount* (the mapping LegacyScoreDecoder uses), then maximum
    // statistics and accuracy are derived with the same helpers.
    private static ScoreInfo buildScore(Ruleset ruleset, OracleWorkingBeatmap working, IBeatmap playable, Mod[] mods, bool classic, Shape shape)
    {
        var c = shape.Counts;
        var score = new ScoreInfo(working.BeatmapInfo, ruleset.RulesetInfo)
        {
            Mods = mods,
            MaxCombo = shape.Combo,
            IsLegacyScore = classic,
            LegacyTotalScore = shape.LegacyTotalScore > 0 ? shape.LegacyTotalScore : null,
        };

        score.SetCount300(c.N300);
        score.SetCount100(c.N100);
        score.SetCount50(c.N50);
        score.SetCountGeki(c.NGeki);
        score.SetCountKatu(c.NKatu);
        score.SetCountMiss(c.NMiss);

        if (ruleset is OsuRuleset && !classic)
        {
            // A lazer osu! score also records slider tails and ticks (see osu-tools OsuSimulateCommand).
            int sliders = playable.HitObjects.Count(h => h is Slider);
            int largeTicks = largeTickCount(playable);

            score.Statistics[HitResult.SliderTailHit] = sliders - c.SliderTailMiss;
            score.Statistics[HitResult.LargeTickHit] = largeTicks - c.LargeTickMiss;
            score.Statistics[HitResult.LargeTickMiss] = c.LargeTickMiss;

            score.MaximumStatistics[HitResult.Great] = playable.HitObjects.Count;
            score.MaximumStatistics[HitResult.SliderTailHit] = sliders;
            score.MaximumStatistics[HitResult.LargeTickHit] = largeTicks;
        }
        else
        {
            LegacyScoreDecoder.PopulateMaximumStatistics(score, working);
        }

        score.Accuracy = StandardisedScoreMigrationTools.ComputeAccuracy(score, ruleset.CreateScoreProcessor());
        return score;
    }

    private static int largeTickCount(IBeatmap playable)
        => playable.HitObjects.Sum(h => h.NestedHitObjects.Count(n => n is SliderTick or SliderRepeat));

    private static IEnumerable<Shape> shapes(int mode, Ruleset ruleset, OracleWorkingBeatmap working, IBeatmap playable, Mod[] mods, int maxCombo, bool classic,
                                             bool full)
    {
        int combo(double f) => (int)Math.Round(maxCombo * f);
        int frac(int total, double f, int min = 0) => Math.Min(total, Math.Max(min, (int)Math.Round(total * f)));

        var list = new List<Shape>();

        switch (mode)
        {
            case 0:
            {
                int n = playable.HitObjects.Count;
                int sliders = playable.HitObjects.Count(h => h is Slider);
                int ticks = largeTickCount(playable);

                Counts osu(double f100, double f50, double fMiss, int minMiss, double fTail, double fTick)
                {
                    int miss = frac(n, fMiss, minMiss);
                    int n100 = Math.Min(n - miss, frac(n, f100));
                    int n50 = Math.Min(n - miss - n100, frac(n, f50));
                    return new Counts(n - miss - n100 - n50, n100, n50, 0, 0, miss,
                        classic ? 0 : frac(sliders, fTail), classic ? 0 : Math.Min(ticks, Math.Max(frac(ticks, fTick), Math.Min(ticks, miss))));
                }

                var choke = osu(0.05, 0.01, 0.01, 1, 0.02, 0.0);
                var lowAcc = osu(0.20, 0.08, 0.05, 1, 0.10, 0.10);

                list.Add(new("SS", new Counts(n, 0, 0, 0, 0, 0), maxCombo));
                if (full) list.Add(new("98FC", osu(0.03, 0.005, 0, 0, 0, 0), maxCombo));
                list.Add(new("choke", choke, combo(0.6)));
                if (full) list.Add(new("lowacc", lowAcc, combo(0.25)));

                if (classic && full)
                {
                    var sim = ((ILegacyRuleset)ruleset).CreateLegacyScoreSimulator();
                    var attrs = sim.Simulate(working, playable);
                    double multiplier = sim.GetLegacyScoreMultiplier(mods, LegacyBeatmapConversionDifficultyInfo.FromBeatmap(working.Beatmap));
                    long maxV1 = attrs.AccuracyScore + (long)Math.Round(attrs.ComboScore * multiplier) + attrs.BonusScore;

                    list.Add(new("legacy-choke", choke, combo(0.6), (long)Math.Round(maxV1 * 0.55)));
                    list.Add(new("legacy-sliderbreak", osu(0.02, 0, 0, 0, 0, 0), combo(0.7), (long)Math.Round(maxV1 * 0.75)));
                    list.Add(new("legacy-lowscore", lowAcc, combo(0.25), (long)Math.Round(maxV1 * 0.03)));
                }

                break;
            }

            case 1:
            {
                int n = playable.HitObjects.Count(h => h is Hit);

                Counts taiko(double f100, double fMiss, int minMiss)
                {
                    int miss = frac(n, fMiss, minMiss);
                    int n100 = Math.Min(n - miss, frac(n, f100));
                    return new Counts(n - miss - n100, n100, 0, 0, 0, miss);
                }

                list.Add(new("SS", new Counts(n, 0, 0, 0, 0, 0), maxCombo));
                if (full) list.Add(new("98FC", taiko(0.04, 0, 0), maxCombo));
                list.Add(new("choke", taiko(0.06, 0.01, 1), combo(0.6)));
                if (full) list.Add(new("lowacc", taiko(0.25, 0.06, 1), combo(0.25)));
                break;
            }

            case 2:
            {
                int fruits = playable.HitObjects.Sum(h => h is Fruit ? 1 : (h as JuiceStream)?.NestedHitObjects.Count(o => o is Fruit) ?? 0);
                int tiny = playable.HitObjects.OfType<JuiceStream>().Sum(s => s.NestedHitObjects.OfType<TinyDroplet>().Count());
                int droplets = playable.HitObjects.OfType<JuiceStream>().Sum(s => s.NestedHitObjects.OfType<Droplet>().Count()) - tiny;

                Counts fruitsCounts(double fFruitMiss, int minMiss, double fDropMiss, double fTinyMiss)
                {
                    int fm = frac(fruits, fFruitMiss, minMiss);
                    int dm = frac(droplets, fDropMiss);
                    int tm = frac(tiny, fTinyMiss);
                    return new Counts(fruits - fm, droplets - dm, tiny - tm, 0, tm, fm + dm);
                }

                list.Add(new("SS", new Counts(fruits, droplets, tiny, 0, 0, 0), maxCombo));
                if (full) list.Add(new("98FC", fruitsCounts(0, 0, 0, 0.05), maxCombo));
                list.Add(new("choke", fruitsCounts(0.01, 1, 0.02, 0.08), combo(0.6)));
                if (full) list.Add(new("lowacc", fruitsCounts(0.05, 1, 0.10, 0.30), combo(0.25)));
                break;
            }

            case 3:
            {
                int notes = playable.HitObjects.Count(h => h is Note);
                int holds = playable.HitObjects.Count(h => h is HoldNote);
                // osu!stable judges a hold note once; lazer judges its head and tail separately.
                int n = notes + (classic ? holds : 2 * holds);

                Counts mania(double f300, double fKatu, double f100, double f50, double fMiss, int minMiss)
                {
                    int miss = frac(n, fMiss, minMiss);
                    int n50 = Math.Min(n - miss, frac(n, f50));
                    int n100 = Math.Min(n - miss - n50, frac(n, f100));
                    int katu = Math.Min(n - miss - n50 - n100, frac(n, fKatu));
                    int n300 = Math.Min(n - miss - n50 - n100 - katu, frac(n, f300));
                    return new Counts(n300, n100, n50, n - miss - n50 - n100 - katu - n300, katu, miss);
                }

                list.Add(new("SS", new Counts(0, 0, 0, n, 0, 0), maxCombo));
                if (full) list.Add(new("98FC", mania(0.12, 0.05, 0.03, 0, 0, 0), maxCombo));
                list.Add(new("choke", mania(0.15, 0.07, 0.04, 0.02, 0.02, 1), combo(0.6)));
                if (full) list.Add(new("lowacc", mania(0.20, 0.10, 0.05, 0.03, 0.03, 1), combo(0.25)));
                break;
            }
        }

        return list;
    }

    private static void writeCase(Utf8JsonWriter w, string name, string mapFile, int mode, int mods, bool classic, Shape shape, ScoreInfo score,
                                  DifficultyAttributes difficulty, PerformanceAttributes? performance)
    {
        var c = shape.Counts;

        w.WriteStartObject();
        w.WriteString("name", name);
        w.WriteString("map_file", mapFile);
        w.WriteNumber("mode", mode);
        w.WriteNumber("mods", mods);
        w.WriteBoolean("classic", classic);

        w.WriteStartObject("score");
        w.WriteNumber("combo", shape.Combo);
        w.WriteNumber("n300", c.N300);
        w.WriteNumber("n100", c.N100);
        w.WriteNumber("n50", c.N50);
        w.WriteNumber("ngeki", c.NGeki);
        w.WriteNumber("nkatu", c.NKatu);
        w.WriteNumber("nmiss", c.NMiss);
        w.WriteNumber("legacy_total_score", shape.LegacyTotalScore);
        w.WriteNumber("slider_tail_miss", c.SliderTailMiss);
        w.WriteNumber("large_tick_miss", c.LargeTickMiss);
        writeDouble(w, "accuracy", score.Accuracy);
        w.WriteStartObject("statistics");
        foreach (var (result, count) in score.Statistics.OrderBy(kv => kv.Key))
            w.WriteNumber(result.ToString(), count);
        w.WriteEndObject();
        w.WriteEndObject();

        w.WriteStartObject("expected_difficulty");
        writeDouble(w, "star_rating", difficulty.StarRating);
        w.WriteNumber("max_combo", difficulty.MaxCombo);
        writeAttributes(w, difficulty, "star_rating", "max_combo");
        w.WriteEndObject();

        w.WriteStartObject("expected_performance");
        writeDouble(w, "total", performance?.Total ?? 0);
        if (performance != null)
            writeAttributes(w, performance, "pp");
        w.WriteEndObject();

        w.WriteEndObject();
    }

    // Every numeric public property, named by its [JsonProperty] (the osu-web attribute names)
    // or its snake_cased C# name when osu! leaves it unannotated.
    private static void writeAttributes(Utf8JsonWriter w, object attributes, params string[] skip)
    {
        w.WriteStartObject("attributes");

        var props = attributes.GetType().GetProperties(BindingFlags.Public | BindingFlags.Instance)
                              .Where(p => p.CanRead && p.GetIndexParameters().Length == 0)
                              .Select(p => (name: p.GetCustomAttribute<JsonPropertyAttribute>()?.PropertyName ?? snake(p.Name), prop: p))
                              .Where(p => !skip.Contains(p.name))
                              .OrderBy(p => p.name, StringComparer.Ordinal);

        foreach (var (name, prop) in props)
        {
            var type = Nullable.GetUnderlyingType(prop.PropertyType) ?? prop.PropertyType;
            object? value = prop.GetValue(attributes);

            if (type == typeof(double) || type == typeof(float))
            {
                if (value == null)
                    w.WriteNull(name);
                else
                    writeDouble(w, name, Convert.ToDouble(value, CultureInfo.InvariantCulture));
            }
            else if (type == typeof(int) || type == typeof(long))
            {
                if (value == null)
                    w.WriteNull(name);
                else
                    w.WriteNumber(name, Convert.ToInt64(value, CultureInfo.InvariantCulture));
            }
            else if (type == typeof(bool))
            {
                w.WriteBoolean(name, (bool)value!);
            }
        }

        w.WriteEndObject();
    }

    private static void writeDouble(Utf8JsonWriter w, string name, double value)
    {
        if (double.IsFinite(value))
            w.WriteNumber(name, value);
        else
            w.WriteNull(name);
    }

    private static string snake(string pascal) => Regex.Replace(pascal, "(?<=[a-z0-9])([A-Z])", "_$1").ToLowerInvariant();
}

/// <summary>
/// Loads a .osu file like osu-tools' ProcessorWorkingBeatmap and the osu! server do:
/// default decoder settings and the map's own ruleset.
/// </summary>
internal class OracleWorkingBeatmap : WorkingBeatmap
{
    private static readonly Ruleset[] rulesets = [new OsuRuleset(), new TaikoRuleset(), new CatchRuleset(), new ManiaRuleset()];

    private readonly Beatmap beatmap;

    public OracleWorkingBeatmap(string file)
        : this(decode(file, applyOffsets: true))
    {
        beatmap.BeatmapInfo.Ruleset = rulesets[beatmap.BeatmapInfo.Ruleset.OnlineID].RulesetInfo;
    }

    private OracleWorkingBeatmap(Beatmap beatmap)
        : base(beatmap.BeatmapInfo, null)
    {
        this.beatmap = beatmap;
    }

    /// <summary>Mirrors osu.Game.Tests DifficultyCalculatorTest.GetBeatmap (no offsets, ruleset forced to the tested one).</summary>
    public static OracleWorkingBeatmap ForTest(string file, Ruleset ruleset)
    {
        var b = decode(file, applyOffsets: false);
        b.BeatmapInfo.Ruleset = ruleset.RulesetInfo;
        return new OracleWorkingBeatmap(b);
    }

    private static Beatmap decode(string file, bool applyOffsets)
    {
        using var stream = File.OpenRead(file);
        using var reader = new LineBufferedReader(stream);
        var decoder = Decoder.GetDecoder<Beatmap>(reader);
        ((LegacyBeatmapDecoder)decoder).ApplyOffsets = applyOffsets;
        return decoder.Decode(reader);
    }

    protected override IBeatmap GetBeatmap() => beatmap;
    public override Texture GetBackground() => throw new NotImplementedException();
    protected override Track GetBeatmapTrack() => throw new NotImplementedException();
    protected override ISkin GetSkin() => throw new NotImplementedException();
    public override Stream GetStream(string storagePath) => throw new NotImplementedException();
}
