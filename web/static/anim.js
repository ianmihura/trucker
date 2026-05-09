// Card animations and UI effects for Trucker
window.TruckerAnim = {
    // animateCardPlay moves a card from a seat to the center area
    cardPlay(seatIndex, card) {
        console.log(`Animating card play from seat ${seatIndex}:`, card);
        // Implementation note: In Phase 6 we use CSS transitions.
        // We'll look for the card element in the seat and transition it to the center.
        // For now, this is a placeholder as the table uses reactive re-rendering.
        // Real animation logic would involve cloning the element or using a FLIP technique.
    },

    // toast shows a brief notification
    toast(message, type = 'info') {
        const game = Alpine.store('game');
        game.error = message;
        setTimeout(() => {
            if (game.error === message) game.error = null;
        }, 3000);
    }
};
