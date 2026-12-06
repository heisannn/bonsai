package beatmap

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Port of LegacyBeatmapDecoder, LegacyDecoder and ConvertHitObjectParser.
// osu! logs and skips any line that throws; every handler here returns an
// error in exactly those cases and the line is skipped.

const (
	latestVersion          = 14
	firstLazerVersion      = 128
	earlyVersionOffset     = 24
	controlPointLeniency   = 5
	maxManiaKeyCount       = 18
	maxCoordinateValue     = 131072
	maxParseValue          = math.MaxInt32
	maxSliderRepeatCount   = 9000
	defaultDifficultyValue = 5
)

var errSkip = errors.New("invalid line")

// ParseBytes decodes a .osu file.
func ParseBytes(b []byte) (*Beatmap, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	return decode(splitLines(string(b)))
}

// Parse decodes a .osu file from r.
func Parse(r io.Reader) (*Beatmap, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return ParseBytes(b)
}

// splitLines splits like StreamReader.ReadLine: on "\r\n", "\r" or "\n".
func splitLines(s string) []string {
	var lines []string
	for len(s) > 0 {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			lines = append(lines, s)
			break
		}
		lines = append(lines, s[:i])
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i++
		}
		s = s[i+1:]
	}
	return lines
}

type section int

const (
	secGeneral section = iota
	secEditor
	secMetadata
	secDifficulty
	secEvents
	secTimingPoints
	secColours
	secHitObjects
	secVariables
	secFonts
	secCatchTheBeat
	secMania
)

var sectionNames = map[string]section{
	"General": secGeneral, "Editor": secEditor, "Metadata": secMetadata, "Difficulty": secDifficulty,
	"Events": secEvents, "TimingPoints": secTimingPoints, "Colours": secColours, "HitObjects": secHitObjects,
	"Variables": secVariables, "Fonts": secFonts, "CatchTheBeat": secCatchTheBeat, "Mania": secMania,
}

// parseSection is Enum.TryParse<Section>: a case-sensitive name or an integer;
// failure yields default(Section), i.e. General.
func parseSection(s string) section {
	s = strings.TrimSpace(s)
	if sec, ok := sectionNames[s]; ok {
		return sec
	}
	if n, err := strconv.Atoi(s); err == nil {
		return section(n)
	}
	return secGeneral
}

type sampleBank int

const (
	bankNone sampleBank = iota
	bankNormal
	bankSoft
	bankDrum
)

// String is LegacySampleBank.ToString().ToLowerInvariant(); undefined values print as numbers.
func (b sampleBank) String() string {
	switch b {
	case bankNone:
		return "none"
	case bankNormal:
		return "normal"
	case bankSoft:
		return "soft"
	case bankDrum:
		return "drum"
	default:
		return strconv.Itoa(int(b))
	}
}

func (b sampleBank) defined() bool { return b >= bankNone && b <= bankDrum }

type decoder struct {
	bm     *Beatmap
	offset float64

	hasApproachRate   bool
	defaultSampleBank sampleBank
	defaultSampleVol  int

	pending     []pendingPoint
	pendingTime float64

	firstObject bool
	lastKind    HitObjectType
}

type pointKind int

const (
	kindTiming pointKind = iota
	kindDifficulty
	kindEffect
	kindSample
)

type pendingPoint struct {
	kind pointKind
	t    TimingPoint
	d    DifficultyPoint
	e    EffectPoint
	s    SamplePoint
}

func decode(lines []string) (*Beatmap, error) {
	// Decoder.GetDecoder: skip leading blank lines, then sniff the header without consuming it.
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return nil, errors.New("beatmap: unknown file format (no content)")
	}

	version := latestVersion
	if header := strings.TrimSpace(lines[0]); strings.HasPrefix(header, "osu file format v") {
		v, err := parseInt(header[strings.LastIndexByte(header, 'v')+1:])
		if err != nil {
			return nil, fmt.Errorf("beatmap: invalid format version %q", header)
		}
		version = v
	}

	d := &decoder{
		bm: &Beatmap{
			FormatVersion: version,
			StackLeniency: 0.7,
			Difficulty: Difficulty{
				HP: defaultDifficultyValue, CS: defaultDifficultyValue,
				OD: defaultDifficultyValue, AR: defaultDifficultyValue,
				SliderMultiplier: 1.4, SliderTickRate: 1,
			},
		},
		defaultSampleVol: 100,
		firstObject:      true,
	}
	if version < 5 {
		d.offset = earlyVersionOffset
	}

	sec := secGeneral
	for _, line := range lines {
		if shouldSkipLine(line) {
			continue
		}
		if sec != secMetadata {
			// Metadata may legitimately contain "//".
			line = stripComments(line)
		}
		line = strings.TrimRightFunc(line, unicode.IsSpace)

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && len(line) >= 2 {
			sec = parseSection(line[1 : len(line)-1])
			continue
		}

		_ = d.parseLine(sec, line)
	}

	d.applyDifficultyRestrictions()
	d.flushPendingPoints()

	bm := d.bm
	slices.SortStableFunc(bm.HitObjects, func(a, b HitObject) int { return compareDouble(a.StartTime, b.StartTime) })
	d.postProcessBreaks()
	for i := range bm.HitObjects {
		d.applyDefaults(&bm.HitObjects[i])
		d.applySamples(&bm.HitObjects[i])
	}
	return bm, nil
}

func shouldSkipLine(line string) bool {
	t := strings.TrimLeftFunc(line, unicode.IsSpace)
	return t == "" || strings.HasPrefix(t, "//")
}

func stripComments(line string) string {
	if i := strings.Index(line, "//"); i > 0 {
		return line[:i]
	}
	return line
}

func splitKeyVal(line string) (string, string) {
	k, v, _ := strings.Cut(line, ":")
	return strings.TrimSpace(k), strings.TrimSpace(v)
}

func (d *decoder) parseLine(sec section, line string) error {
	switch sec {
	case secGeneral:
		return d.handleGeneral(line)
	case secDifficulty:
		return d.handleDifficulty(line)
	case secEvents:
		return d.handleEvent(line)
	case secTimingPoints:
		return d.handleTimingPoint(line)
	case secHitObjects:
		return d.handleHitObject(line)
	}
	return nil
}

func (d *decoder) handleGeneral(line string) error {
	key, value := splitKeyVal(line)
	switch key {
	case "SampleSet":
		b, err := parseSampleBankName(value)
		if err != nil {
			return err
		}
		d.defaultSampleBank = b
	case "SampleVolume":
		v, err := parseInt(value)
		if err != nil {
			return err
		}
		d.defaultSampleVol = v
	case "StackLeniency":
		v, err := parseFloat(value, maxParseValue, false)
		if err != nil {
			return err
		}
		d.bm.StackLeniency = v
	case "Mode":
		v, err := parseInt(value)
		if err != nil {
			return err
		}
		if v < ModeOsu || v > ModeMania {
			return errSkip
		}
		d.bm.Mode = v
	case "SpecialStyle":
		v, err := parseInt(value)
		if err != nil {
			return err
		}
		d.bm.SpecialStyle = v == 1
	}
	return nil
}

// parseSampleBankName is Enum.Parse<LegacySampleBank>: a case-sensitive name or an integer.
func parseSampleBankName(s string) (sampleBank, error) {
	switch s {
	case "None":
		return bankNone, nil
	case "Normal":
		return bankNormal, nil
	case "Soft":
		return bankSoft, nil
	case "Drum":
		return bankDrum, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	return sampleBank(n), nil
}

func (d *decoder) handleDifficulty(line string) error {
	key, value := splitKeyVal(line)
	diff := &d.bm.Difficulty
	switch key {
	case "HPDrainRate", "CircleSize", "OverallDifficulty", "ApproachRate":
		v, err := parseFloat(value, maxParseValue, false)
		if err != nil {
			return err
		}
		switch key {
		case "HPDrainRate":
			diff.HP = v
		case "CircleSize":
			diff.CS = v
		case "OverallDifficulty":
			diff.OD = v
			// Old maps without ApproachRate use OD for it.
			if !d.hasApproachRate {
				diff.AR = v
			}
		case "ApproachRate":
			diff.AR = v
			d.hasApproachRate = true
		}
	case "SliderMultiplier", "SliderTickRate":
		v, err := parseDouble(value, maxParseValue, false)
		if err != nil {
			return err
		}
		if key == "SliderMultiplier" {
			diff.SliderMultiplier = v
		} else {
			diff.SliderTickRate = v
		}
	}
	return nil
}

func (d *decoder) handleEvent(line string) error {
	split := strings.Split(line, ",")
	if !isBreakEvent(split[0]) {
		return nil
	}
	if len(split) < 3 {
		return errSkip
	}
	start, err := parseDouble(split[1], maxParseValue, false)
	if err != nil {
		return err
	}
	end, err := parseDouble(split[2], maxParseValue, false)
	if err != nil {
		return err
	}
	start += d.offset
	end = math.Max(start, end+d.offset)

	// SortedList.Add inserts after existing equal elements.
	br := BreakPeriod{StartTime: start, EndTime: end}
	i := len(d.bm.Breaks)
	for i > 0 && compareDouble(d.bm.Breaks[i-1].StartTime, start) > 0 {
		i--
	}
	d.bm.Breaks = slices.Insert(d.bm.Breaks, i, br)
	return nil
}

// isBreakEvent is Enum.TryParse<LegacyEventType> resolving to Break (2).
func isBreakEvent(s string) bool {
	s = strings.TrimSpace(s)
	if s == "Break" {
		return true
	}
	n, err := strconv.Atoi(s)
	return err == nil && n == 2
}

func (d *decoder) handleTimingPoint(line string) error {
	split := strings.Split(line, ",")
	if len(split) < 2 {
		return errSkip
	}

	time, err := parseDouble(strings.TrimSpace(split[0]), maxParseValue, false)
	if err != nil {
		return err
	}
	time += d.offset

	// NaN is allowed: some maps use a NaN slider velocity to disable tick generation.
	beatLength, err := parseDouble(strings.TrimSpace(split[1]), maxParseValue, true)
	if err != nil {
		return err
	}
	// NaN compares false, keeping the multiplier at 1.
	speedMultiplier := 1.0
	if beatLength < 0 {
		speedMultiplier = 100.0 / -beatLength
	}

	timeSignature := 4
	if len(split) >= 3 {
		if split[2] == "" {
			return errSkip
		}
		if split[2][0] != '0' {
			n, err := parseInt(split[2])
			if err != nil {
				return err
			}
			if n <= 0 {
				return errSkip
			}
			timeSignature = n
		}
	}

	sampleSet := d.defaultSampleBank
	if len(split) >= 4 {
		n, err := parseInt(split[3])
		if err != nil {
			return err
		}
		sampleSet = sampleBank(n)
	}

	customSampleBank := 0
	if len(split) >= 5 {
		if customSampleBank, err = parseInt(split[4]); err != nil {
			return err
		}
	}

	sampleVolume := d.defaultSampleVol
	if len(split) >= 6 {
		if sampleVolume, err = parseInt(split[5]); err != nil {
			return err
		}
	}

	timingChange := true
	if len(split) >= 7 {
		if split[6] == "" {
			return errSkip
		}
		timingChange = split[6][0] == '1'
	}

	kiai, omitFirstBarLine := false, false
	if len(split) >= 8 {
		flags, err := parseInt(split[7])
		if err != nil {
			return err
		}
		kiai = flags&1 != 0
		omitFirstBarLine = flags&8 != 0
	}

	bank := sampleSet.String()
	if bank == "none" {
		bank = "normal"
	}

	if timingChange {
		if math.IsNaN(beatLength) {
			return errSkip
		}
		d.addControlPoint(time, pendingPoint{kind: kindTiming, t: TimingPoint{
			Time:             time,
			BeatLength:       clampF64(beatLength, 6, 60000),
			TimeSignature:    timeSignature,
			OmitFirstBarLine: omitFirstBarLine,
		}}, true)
	}

	d.addControlPoint(time, pendingPoint{kind: kindDifficulty, d: DifficultyPoint{
		Time:           time,
		SliderVelocity: clampF64(speedMultiplier, 0.1, 10),
		GenerateTicks:  !math.IsNaN(beatLength),
	}}, timingChange)

	effect := EffectPoint{Time: time, KiaiMode: kiai, ScrollSpeed: 1}
	// osu!taiko and osu!mania scroll with effect points rather than difficulty points.
	if d.bm.Mode == ModeTaiko || d.bm.Mode == ModeMania {
		effect.ScrollSpeed = clampF64(speedMultiplier, 0.01, 10)
	}
	d.addControlPoint(time, pendingPoint{kind: kindEffect, e: effect}, timingChange)

	d.addControlPoint(time, pendingPoint{kind: kindSample, s: SamplePoint{
		Time:             time,
		SampleBank:       bank,
		SampleVolume:     min(max(sampleVolume, 0), 100),
		CustomSampleBank: customSampleBank,
	}}, timingChange)
	return nil
}

// addControlPoint queues points sharing a time; inherited points (appended
// last) override uninherited ones (inserted first) when flushed.
func (d *decoder) addControlPoint(time float64, p pendingPoint, timingChange bool) {
	if time != d.pendingTime {
		d.flushPendingPoints()
	}
	if timingChange {
		d.pending = slices.Insert(d.pending, 0, p)
	} else {
		d.pending = append(d.pending, p)
	}
	d.pendingTime = time
}

func (d *decoder) flushPendingPoints() {
	var seen [4]bool
	cp := &d.bm.ControlPoints
	for i := len(d.pending) - 1; i >= 0; i-- {
		p := d.pending[i]
		if seen[p.kind] {
			continue
		}
		seen[p.kind] = true
		switch p.kind {
		case kindTiming:
			p.t.Time = d.pendingTime
			cp.addTiming(p.t)
		case kindDifficulty:
			p.d.Time = d.pendingTime
			cp.addDifficulty(p.d)
		case kindEffect:
			p.e.Time = d.pendingTime
			cp.addEffect(p.e)
		case kindSample:
			p.s.Time = d.pendingTime
			cp.addSample(p.s)
		}
	}
	d.pending = d.pending[:0]
}

func (d *decoder) applyDifficultyRestrictions() {
	diff := &d.bm.Difficulty
	diff.HP = clampF32(diff.HP, 0, 10)
	// mania uses circle size for key count, hence the different range.
	if d.bm.Mode == ModeMania {
		diff.CS = clampF32(diff.CS, 1, maxManiaKeyCount)
	} else {
		diff.CS = clampF32(diff.CS, 0, 10)
	}
	diff.OD = clampF32(diff.OD, 0, 10)
	diff.AR = clampF32(diff.AR, 0, 10)
	diff.SliderMultiplier = clampF64(diff.SliderMultiplier, 0.4, 3.6)
	diff.SliderTickRate = clampF64(diff.SliderTickRate, 0.5, 8)
}

func (d *decoder) postProcessBreaks() {
	breaks := d.bm.Breaks
	current := 0
	for i := range d.bm.HitObjects {
		h := &d.bm.HitObjects[i]
		forceNewCombo := false
		for current < len(breaks) && breaks[current].EndTime < h.StartTime {
			forceNewCombo = true
			current++
		}
		h.NewCombo = h.NewCombo || forceNewCombo
	}
}

// applyDefaults is ConvertSlider.ApplyDefaultsToSelf with the slider velocity
// of the difficulty point at the slider's start.
func (d *decoder) applyDefaults(h *HitObject) {
	s := h.Slider
	if s == nil {
		return
	}
	dp := d.bm.DifficultyPointAt(h.StartTime)
	s.GenerateTicks = dp.GenerateTicks
	s.SliderVelocityMultiplier = dp.SliderVelocity

	const baseScoringDistance = 100
	scoringDistance := baseScoringDistance * d.bm.Difficulty.SliderMultiplier * s.SliderVelocityMultiplier
	s.Velocity = scoringDistance / d.bm.TimingPointAt(h.StartTime).BeatLength
	h.EndTime = h.StartTime + float64(s.SpanCount())*s.Path.Distance()/s.Velocity
}

func (d *decoder) applySamples(h *HitObject) {
	if s := h.Slider; s != nil {
		applySamplePoint(h.Samples, d.bm.SamplePointAt(h.StartTime+controlPointLeniency+1))
		for i, node := range s.NodeSamples {
			time := h.StartTime + float64(float64(i)*h.Duration())/float64(s.SpanCount()) + controlPointLeniency
			applySamplePoint(node, d.bm.SamplePointAt(time))
		}
		return
	}
	applySamplePoint(h.Samples, d.bm.SamplePointAt(h.EndTime+controlPointLeniency))
}

// applySamplePoint is LegacySampleControlPoint.ApplyTo.
func applySamplePoint(samples []Sample, p SamplePoint) {
	for i := range samples {
		s := &samples[i]
		if s.Filename != "" {
			// FileHitSampleInfo only takes the volume.
			if s.Volume <= 0 {
				s.Volume = p.SampleVolume
			}
			continue
		}
		if s.CustomSampleBank <= 0 {
			s.CustomSampleBank = max(p.CustomSampleBank, 0)
		}
		if s.Volume <= 0 {
			s.Volume = p.SampleVolume
		}
		if !s.bankSpecified {
			s.Bank = p.SampleBank
		}
	}
}

func (d *decoder) handleHitObject(line string) error {
	h, err := d.parseHitObject(line)
	if err != nil {
		return err
	}
	d.bm.HitObjects = append(d.bm.HitObjects, h)
	return nil
}

type sampleBankInfo struct {
	filename         string
	bankForNormal    string
	bankForAdditions string
	volume           int
	customSampleBank int
	editorAutoBank   bool
}

func (d *decoder) parseHitObject(text string) (HitObject, error) {
	split := strings.Split(text, ",")
	if len(split) < 5 {
		return HitObject{}, errSkip
	}

	x, err := parseFloat(split[0], maxCoordinateValue, false)
	if err != nil {
		return HitObject{}, err
	}
	y, err := parseFloat(split[1], maxCoordinateValue, false)
	if err != nil {
		return HitObject{}, err
	}
	x, y = clampF32(x, 0, 512), clampF32(y, 0, 512)
	pos := Vec2{x, y}
	if d.bm.FormatVersion < firstLazerVersion {
		pos = Vec2{float32(int32(x)), float32(int32(y))}
	}

	startTime, err := parseDouble(split[2], maxParseValue, false)
	if err != nil {
		return HitObject{}, err
	}
	startTime += d.offset

	rawType, err := parseInt(split[3])
	if err != nil {
		return HitObject{}, err
	}
	const comboOffsetMask, newComboBit = 0b111 << 4, 1 << 2
	comboOffset := (rawType & comboOffsetMask) >> 4
	rawType &^= comboOffsetMask
	newCombo := rawType&newComboBit != 0
	rawType &^= newComboBit
	typ := HitObjectType(rawType)

	soundInt, err := parseInt(split[4])
	if err != nil {
		return HitObject{}, err
	}
	soundType := HitSoundType(soundInt)

	bankInfo := sampleBankInfo{editorAutoBank: true}
	h := HitObject{StartTime: startTime, EndTime: startTime, Type: typ}

	switch {
	case typ&TypeCircle != 0:
		h.kind = TypeCircle
		h.Position = pos
		h.NewCombo = d.firstObject || d.lastKind == TypeSpinner || newCombo
		if newCombo {
			h.ComboOffset = comboOffset
		}
		// osu! records the object as the previous one before reading banks, even if that then fails.
		d.lastKind = TypeCircle
		if len(split) > 5 {
			if err := readCustomSampleBanks(split[5], &bankInfo, false); err != nil {
				return HitObject{}, err
			}
		}

	case typ&TypeSlider != 0:
		if err := d.parseSlider(&h, split, pos, soundType, &bankInfo); err != nil {
			return HitObject{}, err
		}
		h.NewCombo = d.firstObject || d.lastKind == TypeSpinner || newCombo
		if newCombo {
			h.ComboOffset = comboOffset
		}

	case typ&TypeSpinner != 0:
		if len(split) < 6 {
			return HitObject{}, errSkip
		}
		end, err := parseDouble(split[5], maxParseValue, false)
		if err != nil {
			return HitObject{}, err
		}
		h.kind = TypeSpinner
		h.Position = Vec2{256, 192}
		h.EndTime = startTime + math.Max(0, end+d.offset-startTime)
		h.NewCombo = newCombo
		d.lastKind = TypeSpinner
		if len(split) > 6 {
			if err := readCustomSampleBanks(split[6], &bankInfo, false); err != nil {
				return HitObject{}, err
			}
		}

	case typ&TypeHold != 0:
		end, err := parseDouble(split[2], maxParseValue, false)
		if err != nil {
			return HitObject{}, err
		}
		endTime := math.Max(startTime, end)
		if len(split) > 5 && split[5] != "" {
			ss := strings.Split(split[5], ":")
			end, err := parseDouble(ss[0], maxParseValue, false)
			if err != nil {
				return HitObject{}, err
			}
			endTime = math.Max(startTime, end)
			if err := readCustomSampleBanks(strings.Join(ss[1:], ":"), &bankInfo, false); err != nil {
				return HitObject{}, err
			}
		}
		h.kind = TypeHold
		h.Position = pos
		h.EndTime = startTime + (endTime + d.offset - startTime)

	default:
		return HitObject{}, fmt.Errorf("unknown hit object type %q", split[3])
	}

	h.Samples = convertSoundType(soundType, bankInfo)
	d.firstObject = false
	d.lastKind = h.kind
	return h, nil
}

func (d *decoder) parseSlider(h *HitObject, split []string, pos Vec2, soundType HitSoundType, bankInfo *sampleBankInfo) error {
	if len(split) < 7 {
		return errSkip
	}
	repeatCount, err := parseInt(split[6])
	if err != nil {
		return err
	}
	if repeatCount > maxSliderRepeatCount {
		return errors.New("repeat count is way too high")
	}
	// osu-stable counted the first span as a repeat.
	repeatCount = max(0, repeatCount-1)

	var length *float64
	if len(split) > 7 {
		l, err := parseDouble(split[7], maxCoordinateValue, false)
		if err != nil {
			return err
		}
		if l = math.Max(0, l); l != 0 {
			length = &l
		}
	}

	if len(split) > 10 {
		if err := readCustomSampleBanks(split[10], bankInfo, true); err != nil {
			return err
		}
	}

	nodes := repeatCount + 2

	nodeBankInfos := make([]sampleBankInfo, nodes)
	for i := range nodeBankInfos {
		nodeBankInfos[i] = *bankInfo
	}
	if len(split) > 9 && split[9] != "" {
		sets := strings.Split(split[9], "|")
		for i := 0; i < nodes && i < len(sets); i++ {
			if err := readCustomSampleBanks(sets[i], &nodeBankInfos[i], false); err != nil {
				return err
			}
		}
	}

	nodeSoundTypes := make([]HitSoundType, nodes)
	for i := range nodeSoundTypes {
		nodeSoundTypes[i] = soundType
	}
	if len(split) > 8 && split[8] != "" {
		adds := strings.Split(split[8], "|")
		for i := 0; i < nodes && i < len(adds); i++ {
			// int.TryParse: failure yields 0.
			n, _ := parseInt(adds[i])
			nodeSoundTypes[i] = HitSoundType(n)
		}
	}

	nodeSamples := make([][]Sample, nodes)
	for i := range nodeSamples {
		nodeSamples[i] = convertSoundType(nodeSoundTypes[i], nodeBankInfos[i])
	}

	controlPoints, err := d.convertPathString(split[5], pos)
	if err != nil {
		return err
	}
	path := NewSliderPath(controlPoints, length, false)

	// Zero-length sliders with repeats exploited a stable bug; lazer resets them to a single span.
	if almostEqualsF64(path.Distance(), 0) {
		repeatCount = 0
		nodeSamples = [][]Sample{nodeSamples[0], nodeSamples[len(nodeSamples)-1]}
	}

	h.kind = TypeSlider
	h.Position = pos
	h.Slider = &Slider{
		Path:                     path,
		RepeatCount:              repeatCount,
		NodeSamples:              nodeSamples,
		Velocity:                 1,
		SliderVelocityMultiplier: 1,
		GenerateTicks:            true,
	}
	return nil
}

func readCustomSampleBanks(str string, info *sampleBankInfo, banksOnly bool) error {
	if str == "" {
		return nil
	}
	split := strings.Split(str, ":")
	if len(split) < 2 {
		return errSkip
	}

	b, err := parseInt(split[0])
	if err != nil {
		return err
	}
	bank := sampleBank(b)
	if !bank.defined() {
		bank = bankNormal
	}
	a, err := parseInt(split[1])
	if err != nil {
		return err
	}
	addBank := sampleBank(a)
	if !addBank.defined() {
		addBank = bankNormal
	}

	stringBank := bank.String()
	if bank == bankNone {
		stringBank = ""
	}
	stringAddBank := addBank.String()
	if addBank == bankNone {
		info.editorAutoBank = true
		stringAddBank = ""
	} else {
		info.editorAutoBank = false
	}

	info.bankForNormal = stringBank
	info.bankForAdditions = stringAddBank
	if stringAddBank == "" {
		info.bankForAdditions = stringBank
	}

	if banksOnly {
		return nil
	}
	if len(split) > 2 {
		if info.customSampleBank, err = parseInt(split[2]); err != nil {
			return err
		}
	}
	if len(split) > 3 {
		v, err := parseInt(split[3])
		if err != nil {
			return err
		}
		info.volume = max(0, v)
	}
	info.filename = ""
	if len(split) > 4 {
		info.filename = split[4]
	}
	return nil
}

func convertSoundType(t HitSoundType, info sampleBankInfo) []Sample {
	var out []Sample
	if info.filename == "" {
		// A sound type without the Normal bit still plays the normal sample, as a layered one.
		out = append(out, newLegacySample(SampleNormal, info.bankForNormal, info.volume, true, info.customSampleBank,
			t != 0 && t&HitSoundNormal == 0))
	} else {
		out = append(out, Sample{
			Name: SampleNormal, Bank: "normal", Volume: info.volume, CustomSampleBank: 1,
			Filename: info.filename, bankSpecified: true,
		})
	}
	for _, add := range []struct {
		bit  HitSoundType
		name string
	}{{HitSoundFinish, SampleFinish}, {HitSoundWhistle, SampleWhistle}, {HitSoundClap, SampleClap}} {
		if t&add.bit != 0 {
			out = append(out, newLegacySample(add.name, info.bankForAdditions, info.volume, info.editorAutoBank, info.customSampleBank, false))
		}
	}
	return out
}

func newLegacySample(name, bank string, volume int, editorAutoBank bool, customSampleBank int, isLayered bool) Sample {
	s := Sample{
		Name: name, Bank: bank, Volume: volume, EditorAutoBank: editorAutoBank,
		IsLayered: isLayered, bankSpecified: bank != "",
	}
	if bank == "" {
		s.Bank = "normal"
	}
	if customSampleBank >= 1 {
		s.CustomSampleBank = customSampleBank
	}
	return s
}

type pathSegment struct {
	typ        PathType
	startIndex int
}

func (d *decoder) convertPathString(pointString string, offset Vec2) ([]PathControlPoint, error) {
	parts := strings.Split(pointString, "|")
	points := make([]Vec2, 0, len(parts)+1)
	var segments []pathSegment

	for _, s := range parts {
		if s == "" {
			return nil, errSkip
		}
		if r, _ := utf8.DecodeRuneInString(s); unicode.IsLetter(r) {
			segments = append(segments, pathSegment{convertPathType(s), len(points)})
			if len(points) == 0 {
				points = append(points, Vec2{})
			}
			continue
		}
		p, err := d.readPoint(s, offset)
		if err != nil {
			return nil, err
		}
		points = append(points, p)
	}

	var out []PathControlPoint
	for i, seg := range segments {
		var segPoints []Vec2
		var endPoint *Vec2
		if i < len(segments)-1 {
			end := segments[i+1].startIndex
			segPoints = points[seg.startIndex:end]
			if end >= len(points) {
				// osu! reads a stale pooled buffer slot here and then fails on the empty segment that follows.
				return nil, errSkip
			}
			endPoint = &points[end]
		} else {
			segPoints = points[seg.startIndex:]
		}
		cps, err := d.convertPoints(seg.typ, segPoints, endPoint)
		if err != nil {
			return nil, err
		}
		out = append(out, cps...)
	}
	return out, nil
}

func (d *decoder) readPoint(value string, offset Vec2) (Vec2, error) {
	v := strings.Split(value, ":")
	if len(v) < 2 {
		return Vec2{}, errSkip
	}
	x, err := parseFloat(v[0], maxCoordinateValue, false)
	if err != nil {
		return Vec2{}, err
	}
	y, err := parseFloat(v[1], maxCoordinateValue, false)
	if err != nil {
		return Vec2{}, err
	}
	pos := Vec2{x, y}
	if d.bm.FormatVersion < firstLazerVersion {
		pos = Vec2{float32(int32(x)), float32(int32(y))}
	}
	return pos.Sub(offset), nil
}

func convertPathType(input string) PathType {
	switch input[0] {
	case 'B':
		if len(input) > 1 {
			if degree, err := parseInt(input[1:]); err == nil && degree > 0 {
				return PathType{Type: BSpline, Degree: degree}
			}
		}
		return PathBezier
	case 'L':
		return PathLinear
	case 'P':
		return PathPerfectCurve
	default:
		return PathCatmull
	}
}

func (d *decoder) convertPoints(typ PathType, points []Vec2, endPoint *Vec2) ([]PathControlPoint, error) {
	if len(points) == 0 {
		return nil, errSkip
	}
	vertices := make([]PathControlPoint, len(points))
	for i, p := range points {
		vertices[i].Position = p
	}

	if typ == PathPerfectCurve {
		endPointLength := 0
		if endPoint != nil {
			endPointLength = 1
		}
		if d.bm.FormatVersion < firstLazerVersion {
			if len(vertices)+endPointLength != 3 {
				typ = PathBezier
			} else {
				p2 := endPoint
				if p2 == nil {
					p2 = &points[2]
				}
				if isLinear(points[0], points[1], *p2) {
					// osu-stable special-cased colinear perfect curves to a linear path.
					typ = PathLinear
				}
			}
		} else if len(vertices)+endPointLength > 3 {
			// Lazer supports perfect curves with fewer than 3 points and colinear points.
			typ = PathBezier
		}
	}

	setType := func(i int) {
		t := typ
		vertices[i].Type = &t
	}
	setType(0)

	var out []PathControlPoint
	startIndex, endIndex := 0, 0
	for endIndex++; endIndex < len(vertices); endIndex++ {
		if !vertices[endIndex].Position.Equal(vertices[endIndex-1].Position) {
			continue
		}
		// Legacy Catmull sliders don't support multiple segments (the first point excepted).
		if typ == PathCatmull && endIndex > 1 && d.bm.FormatVersion < firstLazerVersion {
			continue
		}
		if endIndex == len(vertices)-1 {
			continue
		}
		setType(endIndex - 1)
		out = append(out, vertices[startIndex:endIndex]...)
		startIndex = endIndex + 1
	}
	if startIndex < endIndex {
		out = append(out, vertices[startIndex:endIndex]...)
	}
	return out, nil
}

func isLinear(p0, p1, p2 Vec2) bool {
	return almostEqualsF32(0, float32((p1.Y-p0.Y)*(p2.X-p0.X))-float32((p1.X-p0.X)*(p2.Y-p0.Y)))
}

func parseInt(s string) (int, error) {
	n, err := strconv.ParseInt(trimNumberSpace(s), 10, 32)
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func parseFloat(s string, limit float32, allowNaN bool) (float32, error) {
	s, err := normaliseFloat(s)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(s, 32)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, err
	}
	f := float32(v)
	if f < -limit || f > limit {
		return 0, errors.New("value out of range")
	}
	if !allowNaN && f != f {
		return 0, errors.New("not a number")
	}
	return f, nil
}

func parseDouble(s string, limit float64, allowNaN bool) (float64, error) {
	s, err := normaliseFloat(s)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, err
	}
	if v < -limit || v > limit {
		return 0, errors.New("value out of range")
	}
	if !allowNaN && math.IsNaN(v) {
		return 0, errors.New("not a number")
	}
	return v, nil
}

// normaliseFloat adapts NumberStyles.Float | AllowThousands input for
// strconv.ParseFloat: surrounding whitespace is dropped, thousands separators
// in the integer part are removed, and Go-only syntax (hex, underscores) is rejected.
func normaliseFloat(s string) (string, error) {
	s = trimNumberSpace(s)
	if strings.ContainsAny(s, "xX_") {
		return "", errSkip
	}
	intEnd := strings.IndexAny(s, ".eE")
	if intEnd < 0 {
		intEnd = len(s)
	}
	if strings.Contains(s[:intEnd], ",") {
		s = strings.ReplaceAll(s[:intEnd], ",", "") + s[intEnd:]
	}
	return s, nil
}

// trimNumberSpace trims the characters .NET number parsing treats as white space.
func trimNumberSpace(s string) string {
	return strings.Trim(s, " \t\n\v\f\r")
}

// clampF32 is Math.Clamp(float, float, float).
func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
