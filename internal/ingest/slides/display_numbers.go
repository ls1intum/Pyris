package slides

// This file corrects the printed numbers that the vision model has read.

import "slices"

// reconcileDisplayNumbers returns a consistent number for every slide.
// recognized contains what the model has read, or a value below 1 if it has
// seen no number.
//
// The model sees one slide at a time. It misses numbers and sometimes reads
// another number on the slide. The printed number usually has a constant
// distance to the position:
//
//   - If more than half of the numbers have the same distance, it applies to
//     all slides. A slide before the printed number 1 gets -1.
//   - Otherwise, the numbers are kept. A gap is counted on if the numbers on
//     both sides fit together. If not, it is filled with the most frequent
//     distance.
//   - If no number was read, the position is used.
func reconcileDisplayNumbers(recognized []int) []int {
	recognizedAt := make([]int, 0, len(recognized))
	offsetCounts := make(map[int]int)
	var offsets []int
	for index, number := range recognized {
		if number <= 0 {
			continue
		}
		recognizedAt = append(recognizedAt, index)
		offset := number - index - 1
		if offsetCounts[offset] == 0 {
			offsets = append(offsets, offset)
		}
		offsetCounts[offset]++
	}
	// If two distances are equally frequent, the one that occurs first is used.
	offset, count := 0, 0
	for _, candidate := range offsets {
		if offsetCounts[candidate] > count {
			offset, count = candidate, offsetCounts[candidate]
		}
	}
	result := make([]int, len(recognized))
	for index, number := range recognized {
		switch {
		case count*2 > len(recognizedAt):
			snapped := index + 1 + offset
			if snapped <= 0 {
				snapped = -1
			}
			result[index] = snapped
		case number > 0:
			result[index] = number
		default:
			position, _ := slices.BinarySearch(recognizedAt, index)
			replacement := index + 1 + offset
			if position > 0 && position < len(recognizedAt) {
				left, right := recognizedAt[position-1], recognizedAt[position]
				if recognized[right]-recognized[left] == right-left {
					replacement = recognized[left] + index - left
				}
			}
			if replacement <= 0 {
				replacement = index + 1
			}
			result[index] = replacement
		}
	}
	return result
}
